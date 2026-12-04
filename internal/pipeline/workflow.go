package pipeline

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var branchRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,254}$`)

// ValidateBranch applies a conservative git branch name check.
func ValidateBranch(b string) error {
	if !branchRe.MatchString(b) || strings.Contains(b, "..") || strings.Contains(b, "//") ||
		strings.HasSuffix(b, "/") || strings.HasSuffix(b, ".") || strings.HasSuffix(b, ".lock") {
		return fmt.Errorf("invalid branch name")
	}
	return nil
}

// WorkflowParams are the values substituted into the managed workflow.
type WorkflowParams struct {
	ProjectID       string
	Branch          string
	Framework       string
	NodeVersion     string
	PackageManager  string
	APIURL          string
	WorkflowRepo    string
	WorkflowFile    string
	WorkflowVersion string
	TargetArch      string
	InstallCommand  string
	BuildCommand    string
	OutputDir       string
}

// RenderWorkflow builds the workflow file committed to the user's repo.
func RenderWorkflow(w WorkflowParams) []byte {
	q := func(s string) string {
		if strings.ContainsAny(s, "\r\n") {
			return `""`
		}
		return strconv.Quote(s)
	}
	return []byte(fmt.Sprintf(`# Managed by Stranos. Edit lewat dashboard bila memungkinkan.
name: Stranos
on:
  push:
    branches: [ %s ]
  workflow_dispatch:
concurrency:
  group: stranos-${{ github.ref }}
  cancel-in-progress: true
permissions:
  contents: read
  id-token: write
jobs:
  deploy:
    uses: %s/.github/workflows/%s@%s
    with:
      project_id: %s
      api_url: %s
      framework: %s
      node_version: %s
      package_manager: %s
      target_arch: %s
      install_command: %s
      build_command: %s
      output_dir: %s
`, q(w.Branch), w.WorkflowRepo, w.WorkflowFile, w.WorkflowVersion, q(w.ProjectID), q(w.APIURL),
		q(w.Framework), q(w.NodeVersion), q(w.PackageManager), q(w.TargetArch),
		q(w.InstallCommand), q(w.BuildCommand), q(w.OutputDir)))
}
