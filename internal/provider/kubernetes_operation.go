package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/PinkRoccade-CloudSolutions/terraform-provider-mcs/internal/apiclient"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

const (
	kubernetesClustersPath   = "/api/v3/kubernetes/clusters/"
	kubernetesNodePoolsPath  = "/api/v3/kubernetes/node-pools/"
	kubernetesOperationsPath = "/api/v3/kubernetes/operations/"
)

// kubernetesOperationPollInterval is how long to wait between polls of a queued cluster change.
// It is a variable so tests can shorten it.
var kubernetesOperationPollInterval = 10 * time.Second

func kubernetesClusterPath(id string) string {
	return kubernetesClustersPath + id + "/"
}

func kubernetesNodePoolPath(id string) string {
	return kubernetesNodePoolsPath + id + "/"
}

// kubernetesOperationAPIModel is Operation in the v3 API: a queued cluster change (deploy,
// destroy, Node Pool change or upgrade). The job runs the Azure DevOps pipeline and finishes when
// the run has. Cluster is null once a destroy removed it; NodePool is only answered on a Node
// Pool write, so polling keeps the last one seen.
type kubernetesOperationAPIModel struct {
	JobID    int64                  `json:"job_id"`
	Jobname  string                 `json:"jobname"`
	Status   jobNestedString        `json:"status"`
	Result   jobNestedString        `json:"result"`
	Message  *string                `json:"message"`
	Cluster  *kubernetesClusterAPI  `json:"cluster"`
	NodePool *kubernetesNodePoolAPI `json:"node_pool"`
	Upgrade  *kubernetesUpgradeAPI  `json:"upgrade"`
}

// kubernetesUpgradeAPI is the part of a ClusterUpgrade the provider reports on.
type kubernetesUpgradeAPI struct {
	Id           string `json:"id"`
	Status       string `json:"status"`
	ErrorMessage string `json:"error_message"`
}

func (op *kubernetesOperationAPIModel) state() networkOperationState {
	return jobOutcome(op.Status, op.Result)
}

func (op *kubernetesOperationAPIModel) describe() string {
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
	if c := op.Cluster; c != nil && c.ErrorMessage != "" {
		s += fmt.Sprintf("; cluster error: %s", c.ErrorMessage)
	}
	if u := op.Upgrade; u != nil && u.ErrorMessage != "" {
		s += fmt.Sprintf("; upgrade error: %s", u.ErrorMessage)
	}
	return s
}

// waitForKubernetesOperation polls a cluster change until it succeeds, fails, or ctx is done
// (callers bound ctx with the resource timeout). It always returns the most recent operation it
// saw, so a caller can still pick up a cluster the change created before failing.
func waitForKubernetesOperation(ctx context.Context, c *apiclient.Client, op *kubernetesOperationAPIModel) (*kubernetesOperationAPIModel, error) {
	last := op
	for {
		switch last.state() {
		case networkOperationSucceeded:
			return last, nil
		case networkOperationFailed:
			return last, fmt.Errorf("Kubernetes cluster change failed: %s", last.describe())
		}

		select {
		case <-ctx.Done():
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return last, fmt.Errorf("timed out waiting for Kubernetes cluster change: %s", last.describe())
			}
			return last, ctx.Err()
		case <-time.After(kubernetesOperationPollInterval):
		}

		var next kubernetesOperationAPIModel
		if err := c.Get(ctx, fmt.Sprintf("%s%d/", kubernetesOperationsPath, last.JobID), &next); err != nil {
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return last, fmt.Errorf("timed out waiting for Kubernetes cluster change: %s", last.describe())
			}
			return last, fmt.Errorf("polling Kubernetes operation %d: %w", last.JobID, err)
		}
		if next.JobID == 0 {
			next.JobID = last.JobID
		}
		if next.Cluster == nil && next.state() == networkOperationPending {
			next.Cluster = last.Cluster
		}
		if next.NodePool == nil {
			next.NodePool = last.NodePool
		}
		if next.Upgrade == nil {
			next.Upgrade = last.Upgrade
		}
		tflog.Debug(ctx, "polled Kubernetes operation", map[string]interface{}{
			"job_id": next.JobID,
			"status": normalizedJobValue(next.Status),
			"result": normalizedJobValue(next.Result),
		})
		last = &next
	}
}

// waitForGone polls path until the API answers 404, or ctx is done.
func waitForGone(ctx context.Context, c *apiclient.Client, path, what string) error {
	for {
		var raw json.RawMessage
		err := c.Get(ctx, path, &raw)
		if apiclient.IsNotFound(err) {
			return nil
		}
		if err != nil && ctx.Err() == nil {
			return fmt.Errorf("checking whether %s was removed: %w", what, err)
		}

		select {
		case <-ctx.Done():
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return fmt.Errorf("timed out waiting for %s to be removed", what)
			}
			return ctx.Err()
		case <-time.After(kubernetesOperationPollInterval):
		}
	}
}

// kubernetesRefusal explains a 4xx MCS answers a cluster change with, using its own reason. A
// 409 means another change of the cluster is running, no deploy pipeline is configured, or the
// cluster is managed by Terraform and the request did not say it came from Terraform.
func kubernetesRefusal(err error) string {
	reason := apiclient.Detail(err)
	if reason == "" {
		return err.Error()
	}
	if apiclient.IsConflict(err) {
		return fmt.Sprintf("MCS refused the change: %s\n\nIf another change of the cluster is running, wait for it "+
			"to finish and apply again.", reason)
	}
	return fmt.Sprintf("MCS refused the change: %s", reason)
}
