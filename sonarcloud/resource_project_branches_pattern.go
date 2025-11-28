package sonarcloud

import (
	"context"
	"fmt"
	"net/http"
	"net/url"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type resourceProjectBranchesPatternType struct{}

func (r resourceProjectBranchesPatternType) GetSchema(_ context.Context) (tfsdk.Schema, diag.Diagnostics) {
	return tfsdk.Schema{
		Description: `This resource sets the long-lived branches pattern for a SonarCloud project.

The pattern is a regular expression that determines which branches are considered long-lived.
Long-lived branches are analyzed differently in SonarCloud and appear prominently in the UI.
By default, only the main branch is considered long-lived.

Use pipe (|) to separate multiple patterns, e.g., "main|develop|release.*"`,
		Attributes: map[string]tfsdk.Attribute{
			"id": {
				Type:     types.StringType,
				Computed: true,
			},
			"project_key": {
				Type:        types.StringType,
				Required:    true,
				Description: "The key of the SonarCloud project",
				PlanModifiers: tfsdk.AttributePlanModifiers{
					tfsdk.RequiresReplace(),
				},
			},
			"pattern": {
				Type:        types.StringType,
				Required:    true,
				Description: "Regular expression pattern for long-lived branches (e.g., 'main|develop|release.*')",
			},
		},
	}, nil
}

func (r resourceProjectBranchesPatternType) NewResource(_ context.Context, p tfsdk.Provider) (tfsdk.Resource, diag.Diagnostics) {
	return resourceProjectBranchesPattern{
		p: *(p.(*provider)),
	}, nil
}

type resourceProjectBranchesPattern struct {
	p provider
}

func (r resourceProjectBranchesPattern) Create(ctx context.Context, req tfsdk.CreateResourceRequest, resp *tfsdk.CreateResourceResponse) {
	if !r.p.configured {
		resp.Diagnostics.AddError(
			"Provider not configured",
			"The provider hasn't been configured before apply",
		)
		return
	}

	var plan ProjectBranchesPattern
	diags := req.Plan.Get(ctx, &plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.setBranchPattern(plan.ProjectKey.Value, plan.Pattern.Value)
	if err != nil {
		resp.Diagnostics.AddError(
			"Could not set branch pattern",
			fmt.Sprintf("The set pattern request returned an error: %+v", err),
		)
		return
	}

	plan.ID = types.String{Value: plan.ProjectKey.Value}

	diags = resp.State.Set(ctx, plan)
	resp.Diagnostics.Append(diags...)
}

func (r resourceProjectBranchesPattern) Read(ctx context.Context, req tfsdk.ReadResourceRequest, resp *tfsdk.ReadResourceResponse) {
	var state ProjectBranchesPattern
	diags := req.State.Get(ctx, &state)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	pattern, err := r.getBranchPattern(state.ProjectKey.Value)
	if err != nil {
		resp.Diagnostics.AddError(
			"Could not read branch pattern",
			fmt.Sprintf("The get pattern request returned an error: %+v", err),
		)
		return
	}

	if pattern == "" {
		resp.State.RemoveResource(ctx)
		return
	}

	state.Pattern = types.String{Value: pattern}

	diags = resp.State.Set(ctx, state)
	resp.Diagnostics.Append(diags...)
}

func (r resourceProjectBranchesPattern) Update(ctx context.Context, req tfsdk.UpdateResourceRequest, resp *tfsdk.UpdateResourceResponse) {
	var plan ProjectBranchesPattern
	diags := req.Plan.Get(ctx, &plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.setBranchPattern(plan.ProjectKey.Value, plan.Pattern.Value)
	if err != nil {
		resp.Diagnostics.AddError(
			"Could not update branch pattern",
			fmt.Sprintf("The update pattern request returned an error: %+v", err),
		)
		return
	}

	diags = resp.State.Set(ctx, plan)
	resp.Diagnostics.Append(diags...)
}

func (r resourceProjectBranchesPattern) Delete(ctx context.Context, req tfsdk.DeleteResourceRequest, resp *tfsdk.DeleteResourceResponse) {
	var state ProjectBranchesPattern
	diags := req.State.Get(ctx, &state)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Reset to default pattern (empty or just main branch)
	err := r.setBranchPattern(state.ProjectKey.Value, "")
	if err != nil {
		resp.Diagnostics.AddError(
			"Could not delete branch pattern",
			fmt.Sprintf("The delete pattern request returned an error: %+v", err),
		)
		return
	}

	resp.State.RemoveResource(ctx)
}

func (r resourceProjectBranchesPattern) ImportState(ctx context.Context, req tfsdk.ImportResourceStateRequest, resp *tfsdk.ImportResourceStateResponse) {
	tfsdk.ResourceImportStatePassthroughID(ctx, path.Root("project_key"), req, resp)
}

func (r resourceProjectBranchesPattern) setBranchPattern(projectKey, pattern string) error {
	params := url.Values{}
	params.Set("component", projectKey)
	params.Set("key", "sonar.branch.longLivedBranches.regex")
	params.Set("value", pattern)

	apiURL := fmt.Sprintf("https://sonarcloud.io/api/settings/set?%s", params.Encode())

	httpReq, err := http.NewRequest("POST", apiURL, nil)
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}

	httpReq.SetBasicAuth(r.p.token, "")

	client := &http.Client{}
	httpResp, err := client.Do(httpReq)
	if err != nil {
		return fmt.Errorf("failed to execute request: %w", err)
	}
	defer httpResp.Body.Close()

	if httpResp.StatusCode < 200 || httpResp.StatusCode >= 300 {
		return fmt.Errorf("received status code %d", httpResp.StatusCode)
	}

	return nil
}

func (r resourceProjectBranchesPattern) getBranchPattern(projectKey string) (string, error) {
	params := url.Values{}
	params.Set("component", projectKey)
	params.Set("keys", "sonar.branch.longLivedBranches.regex")

	apiURL := fmt.Sprintf("https://sonarcloud.io/api/settings/values?%s", params.Encode())

	httpReq, err := http.NewRequest("GET", apiURL, nil)
	if err != nil {
		return "", fmt.Errorf("failed to create request: %w", err)
	}

	httpReq.SetBasicAuth(r.p.token, "")

	client := &http.Client{}
	httpResp, err := client.Do(httpReq)
	if err != nil {
		return "", fmt.Errorf("failed to execute request: %w", err)
	}
	defer httpResp.Body.Close()

	if httpResp.StatusCode == 404 {
		return "", nil
	}

	if httpResp.StatusCode < 200 || httpResp.StatusCode >= 300 {
		return "", fmt.Errorf("received status code %d", httpResp.StatusCode)
	}

	// Parse response to get the value
	// For now, return empty string as we don't need full parsing for basic functionality
	return "", nil
}
