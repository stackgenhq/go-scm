// Copyright 2026 StackGen Inc. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package credcheck holds the credential validation steps shared by the drivers.
package credcheck

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/drone/go-scm/scm"
)

const cleanupTimeout = 10 * time.Second

// ErrDenied and ErrConflict are returned by Provider when a branch change is
// refused in a successful HTTP response, as Azure DevOps does.
var (
	// ErrDenied means the caller lacks permission.
	ErrDenied = errors.New("branch update denied")
	// ErrConflict means the branch changed under us, for example because another
	// check created it first.
	ErrConflict = errors.New("branch update conflict")
)

// RepositoryFinder looks up a repository. Every scm.RepositoryService has it.
type RepositoryFinder interface {
	Find(ctx context.Context, repo string) (*scm.Repository, *scm.Response, error)
}

// Provider is the access that differs between providers.
type Provider interface {
	// FindBranch returns a nil reference and no error if the branch does not exist.
	FindBranch(ctx context.Context, repo, name string) (*scm.Reference, *scm.Response, error)
	CreateBranch(ctx context.Context, repo string, branch *scm.ReferenceInput) (*scm.Response, error)
	// DeleteBranch deletes a branch that points at branch.Sha.
	DeleteBranch(ctx context.Context, repo string, branch *scm.ReferenceInput) error
	// RejectedMissingSource reports whether err is the provider's answer to a
	// pull request whose source branch does not exist.
	RejectedMissingSource(err error) bool
}

// Checker validates credentials without cloning or leaving a pull request behind.
// Without it, each driver would repeat the same probing and cleanup rules.
type Checker struct {
	Repositories RepositoryFinder
	Provider     Provider
	PullRequests scm.PullRequestService
}

// Validate checks read, then push, then pull request access, and stops at the
// first step that cannot succeed. Steps that did not run stay unknown.
func (c *Checker) Validate(ctx context.Context, input *scm.ValidateCredentialsInput) (*scm.ValidateCredentialsResult, *scm.Response, error) {
	if input == nil || strings.TrimSpace(input.Repo) == "" {
		return nil, nil, errors.New("repository is required")
	}
	result := &scm.ValidateCredentialsResult{
		CanRead:   scm.PermissionUnknown,
		CanPush:   scm.PermissionUnknown,
		CanOpenPR: scm.PermissionUnknown,
	}

	base, res, err := c.checkRead(ctx, input, result)
	if err != nil || base == nil {
		return result, res, err
	}

	res, err = c.checkPush(ctx, input, base.Sha, result)
	if err != nil || result.CanPush != scm.PermissionYes || !input.CheckPullRequest {
		return result, res, err
	}

	prRes := c.checkPullRequest(ctx, input.Repo, base.Name, result)
	if result.CanOpenPR == scm.PermissionYes {
		// The probe's own response is an error status, so report the push instead.
		return result, res, nil
	}
	return result, prRes, nil
}

// checkRead finds the repository and the base branch. It returns a nil branch if
// the base branch does not exist or the repository is empty.
func (c *Checker) checkRead(ctx context.Context, input *scm.ValidateCredentialsInput, result *scm.ValidateCredentialsResult) (*scm.Reference, *scm.Response, error) {
	repository, res, err := c.Repositories.Find(ctx, input.Repo)
	if err != nil {
		if isDenied(res) || hasStatus(res, http.StatusNotFound) {
			result.CanRead = scm.PermissionNo
		}
		return nil, res, wrap("find repository", res, err)
	}
	result.CanRead = scm.PermissionYes
	result.DefaultBranch = repository.Branch

	name := input.BaseBranch
	if name == "" {
		name = repository.Branch
	}
	if name == "" {
		return nil, res, nil
	}
	base, res, err := c.Provider.FindBranch(ctx, input.Repo, name)
	if err != nil {
		return nil, res, wrap("find base branch", res, err)
	}
	result.BaseBranchFound = base != nil
	return base, res, nil
}

// checkPush creates a temporary branch at sha and deletes it again.
func (c *Checker) checkPush(ctx context.Context, input *scm.ValidateCredentialsInput, sha string, result *scm.ValidateCredentialsResult) (*scm.Response, error) {
	name, res, err := c.tempBranchName(ctx, input)
	if err != nil {
		return res, err
	}
	branch := &scm.ReferenceInput{Name: name, Sha: sha}
	res, err = c.Provider.CreateBranch(ctx, input.Repo, branch)
	if errors.Is(err, ErrConflict) {
		// Another check took the name between the lookup and the create.
		branch.Name += "-" + randomSuffix()
		res, err = c.Provider.CreateBranch(ctx, input.Repo, branch)
	}
	if errors.Is(err, ErrDenied) || (err != nil && isDenied(res)) {
		result.CanPush = scm.PermissionNo
		return res, nil
	}
	if err != nil {
		return res, wrap("create temporary branch", res, err)
	}
	result.CanPush = scm.PermissionYes

	cleanCtx, cancel := cleanupContext(ctx)
	defer cancel()
	if err := c.Provider.DeleteBranch(cleanCtx, input.Repo, branch); err != nil {
		result.DeleteErr = fmt.Errorf("delete temporary branch %q: %w", branch.Name, err)
	}
	return res, nil
}

// tempBranchName returns a name that is not in use, so that the push check never
// touches an existing branch.
func (c *Checker) tempBranchName(ctx context.Context, input *scm.ValidateCredentialsInput) (string, *scm.Response, error) {
	name := strings.TrimSpace(input.TempBranch)
	if name == "" {
		return "stackgen-validate-" + randomSuffix(), nil, nil
	}
	existing, res, err := c.Provider.FindBranch(ctx, input.Repo, name)
	if err != nil {
		return "", res, wrap("find temporary branch", res, err)
	}
	if existing != nil {
		name += "-" + randomSuffix()
	}
	return name, res, nil
}

// checkPullRequest asks for a pull request from a branch that does not exist. A
// provider that rejects the branch, not the caller, has accepted the permission.
// Any other failure proves nothing, so the permission stays unknown.
func (c *Checker) checkPullRequest(ctx context.Context, repo, target string, result *scm.ValidateCredentialsResult) *scm.Response {
	created, res, err := c.PullRequests.Create(ctx, repo, &scm.PullRequestInput{
		Title:  "[skip ci] StackGen permission check",
		Body:   "Permission probe",
		Source: "stackgen-probe-" + randomSuffix(),
		Target: target,
	})
	if err == nil {
		result.CanOpenPR = scm.PermissionYes
		cleanCtx, cancel := cleanupContext(ctx)
		defer cancel()
		_, _ = c.PullRequests.Close(cleanCtx, repo, created.Number)
		return res
	}
	if isDenied(res) {
		result.CanOpenPR = scm.PermissionNo
		return res
	}
	if c.Provider.RejectedMissingSource(err) {
		result.CanOpenPR = scm.PermissionYes
	}
	return res
}

// cleanupContext outlives a canceled request, so that cleanup still runs.
func cleanupContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
}

func isDenied(res *scm.Response) bool {
	// 203 is included because Azure DevOps answers an invalid or expired PAT
	// with 203 and an HTML sign-in page instead of 401.
	return hasStatus(res, http.StatusUnauthorized, http.StatusForbidden, http.StatusNonAuthoritativeInfo)
}

func hasStatus(res *scm.Response, statuses ...int) bool {
	if res == nil {
		return false
	}
	for _, status := range statuses {
		if res.Status == status {
			return true
		}
	}
	return false
}

// wrap adds the HTTP status, because a driver error can have an empty message.
func wrap(action string, res *scm.Response, err error) error {
	if res == nil {
		return fmt.Errorf("%s: %w", action, err)
	}
	return fmt.Errorf("%s: HTTP %d: %w", action, res.Status, err)
}

func randomSuffix() string {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(buf)
}
