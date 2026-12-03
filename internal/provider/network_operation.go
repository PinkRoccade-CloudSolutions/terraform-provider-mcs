package provider

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/PinkRoccade-CloudSolutions/terraform-provider-mcs/internal/apiclient"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

// networkOperationPollInterval is how long to wait between polls of a queued network deploy or
// teardown. It is a variable so tests can shorten it.
var networkOperationPollInterval = 5 * time.Second

// networkOperationAPIModel is a queued deploy, undeploy, DHCP or BGP change (NetworkOperation in
// the v3 API). Network is filled in once the deploy has written the Network row; DhcpLease once a
// static lease change has written the lease row. BgpPrefix is the BGP Prefix row a POST or PATCH
// saved: BGP Prefix writes answer a BgpPrefixOperation, a NetworkOperation with that row. Polling
// the operation answers a plain NetworkOperation without it, so the poll keeps it.
// Steps and Rollback are only filled in for V2 jobs.
type networkOperationAPIModel struct {
	JobID     int64                        `json:"job_id"`
	Jobname   string                       `json:"jobname"`
	DryRun    bool                         `json:"dry_run"`
	Status    jobNestedString              `json:"status"`
	Result    jobNestedString              `json:"result"`
	Message   *string                      `json:"message"`
	Network   *networkV3APIModel           `json:"network"`
	DhcpLease *dhcpLeaseAPIModel           `json:"dhcp_lease"`
	BgpPrefix *bgpPrefixAPIModel           `json:"bgp_prefix"`
	Steps     []networkOperationStep       `json:"steps"`
	Rollback  *networkOperationRollbackAPI `json:"rollback"`
	// Warnings (V2) lists what succeeded with a caveat, e.g. a deferred FortiManager install.
	Warnings []string `json:"warnings"`
}

type networkOperationStep struct {
	Name      string                   `json:"name"`
	State     string                   `json:"state"`
	Attempts  int64                    `json:"attempts"`
	LastError string                   `json:"last_error"`
	Changes   []networkOperationChange `json:"changes"`
}

// networkOperationChange is what a dry run found an infrastructure step would do.
type networkOperationChange struct {
	System     string  `json:"system"`
	Datacenter *string `json:"datacenter"`
	Action     string  `json:"action"`
	Object     string  `json:"object"`
	Detail     string  `json:"detail"`
}

type networkOperationRollbackAPI struct {
	State         string   `json:"state"`
	FailedStep    *string  `json:"failed_step"`
	Error         string   `json:"error"`
	LeftoverSteps []string `json:"leftover_steps"`
}

type networkOperationState int

const (
	networkOperationPending networkOperationState = iota
	networkOperationSucceeded
	networkOperationFailed
)

// MCS jobs report progress in `status` (e.g. RUNNING, then PROCESSED once the job has stopped)
// and the outcome in `result` (e.g. PENDING, then SUCCESS or EXCEPTION). Values are matched
// case-insensitively. The result decides the outcome; a job whose status says it has stopped
// without a success result counts as failed, so an unknown failure result cannot leave Terraform
// waiting until the timeout.
var (
	networkOperationSuccessResults = map[string]bool{
		"success": true, "successful": true, "succeeded": true,
	}
	networkOperationFailureResults = map[string]bool{
		"exception": true, "failed": true, "failure": true, "error": true,
		"cancelled": true, "canceled": true, "aborted": true,
	}
	networkOperationStoppedStatuses = map[string]bool{
		"processed": true, "finished": true, "completed": true, "done": true,
		"failed": true, "error": true, "cancelled": true, "canceled": true, "aborted": true,
	}
)

func normalizedJobValue(v jobNestedString) string {
	if v.Value == nil {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(*v.Value))
}

func (op *networkOperationAPIModel) state() networkOperationState {
	return jobOutcome(op.Status, op.Result)
}

// jobOutcome judges an MCS job from its status and result; the Kubernetes operations report
// them the same way as the networking ones.
func jobOutcome(statusValue, resultValue jobNestedString) networkOperationState {
	status, result := normalizedJobValue(statusValue), normalizedJobValue(resultValue)
	switch {
	case networkOperationSuccessResults[result]:
		return networkOperationSucceeded
	case networkOperationFailureResults[result], networkOperationStoppedStatuses[status]:
		return networkOperationFailed
	default:
		return networkOperationPending
	}
}

// describe summarises the job for error messages.
func (op *networkOperationAPIModel) describe() string {
	s := fmt.Sprintf("job %d", op.JobID)
	if op.Jobname != "" {
		s += fmt.Sprintf(" (%s)", op.Jobname)
	}
	if v := op.Status.Value; v != nil {
		s += fmt.Sprintf(", status %q", *v)
	}
	if v := op.Result.Value; v != nil {
		s += fmt.Sprintf(", result %q", *v)
	}
	if op.Message != nil && *op.Message != "" {
		s += fmt.Sprintf(": %s", *op.Message)
	}
	if rb := op.Rollback; rb != nil {
		s += fmt.Sprintf("; rollback %s", rb.State)
		if rb.FailedStep != nil && *rb.FailedStep != "" {
			s += fmt.Sprintf(" after step %q failed", *rb.FailedStep)
		}
		if rb.Error != "" {
			s += fmt.Sprintf(": %s", rb.Error)
		}
		if len(rb.LeftoverSteps) > 0 {
			s += fmt.Sprintf(" (configuration may remain for: %s)", strings.Join(rb.LeftoverSteps, ", "))
		}
	}
	return s
}

// addWarnings reports the caveats a finished operation returned as Terraform warnings.
func (op *networkOperationAPIModel) addWarnings(summary string, diags *diag.Diagnostics) {
	if op == nil {
		return
	}
	for _, w := range op.Warnings {
		if w = strings.TrimSpace(w); w != "" {
			diags.AddWarning(summary, w)
		}
	}
}

// waitForNetworkOperation polls a networking job until it succeeds, fails, or ctx is done
// (callers bound ctx with the resource timeout). It always returns the most recent job it saw,
// so a caller can still pick up a Network the job created before failing or timing out.
func waitForNetworkOperation(ctx context.Context, c *apiclient.Client, op *networkOperationAPIModel) (*networkOperationAPIModel, error) {
	last := op
	for {
		switch last.state() {
		case networkOperationSucceeded:
			return last, nil
		case networkOperationFailed:
			return last, fmt.Errorf("network operation failed: %s", last.describe())
		}

		select {
		case <-ctx.Done():
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return last, fmt.Errorf("timed out waiting for network operation: %s", last.describe())
			}
			return last, ctx.Err()
		case <-time.After(networkOperationPollInterval):
		}

		var next networkOperationAPIModel
		if err := c.Get(ctx, fmt.Sprintf("/api/v3/networking/operations/%d/", last.JobID), &next); err != nil {
			// The deadline can expire mid-request; report that as the timeout it is.
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return last, fmt.Errorf("timed out waiting for network operation: %s", last.describe())
			}
			return last, fmt.Errorf("polling network operation %d: %w", last.JobID, err)
		}
		if next.JobID == 0 {
			next.JobID = last.JobID
		}
		if next.Network == nil {
			next.Network = last.Network
		}
		if next.DhcpLease == nil {
			next.DhcpLease = last.DhcpLease
		}
		if next.BgpPrefix == nil {
			next.BgpPrefix = last.BgpPrefix
		}
		tflog.Debug(ctx, "polled network operation", map[string]interface{}{
			"job_id": next.JobID,
			"status": normalizedJobValue(next.Status),
			"result": normalizedJobValue(next.Result),
		})
		last = &next
	}
}

// applyNetworkChange waits for a queued change of an existing network (DHCP, BGP peering) and adds
// the job's warnings under warningSummary. A job that finished unsuccessfully has been rolled back,
// so rolledBack tells the caller that nothing changed; otherwise (a timeout or a polling error)
// the outcome is unknown.
func applyNetworkChange(ctx context.Context, c *apiclient.Client, op *networkOperationAPIModel, warningSummary string, diags *diag.Diagnostics) (final *networkOperationAPIModel, rolledBack bool, err error) {
	final, err = waitForNetworkOperation(ctx, c, op)
	if err != nil {
		return final, final.state() == networkOperationFailed, err
	}
	final.addWarnings(warningSummary, diags)
	return final, false, nil
}

// networkChangeError explains a failed change of an existing network.
func networkChangeError(err error, rolledBack bool) string {
	if rolledBack {
		return fmt.Sprintf("%s\n\nThe change was rolled back: the FortiGate and MCS are as they were before.", err)
	}
	return fmt.Sprintf("%s\n\nThe change may still be applied; check the job in MCS.", err)
}

// waitForNetworkGone polls a network until the API answers 404, or ctx is done.
func waitForNetworkGone(ctx context.Context, c *apiclient.Client, networkPath string) error {
	for {
		var n networkV3APIModel
		err := c.Get(ctx, networkPath, &n)
		if apiclient.IsNotFound(err) {
			return nil
		}
		if err != nil && ctx.Err() == nil {
			return fmt.Errorf("checking whether network was removed: %w", err)
		}

		select {
		case <-ctx.Done():
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return fmt.Errorf("timed out waiting for network %s to be removed", networkPath)
			}
			return ctx.Err()
		case <-time.After(networkOperationPollInterval):
		}
	}
}
