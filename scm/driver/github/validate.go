// Copyright 2026 StackGen Inc. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package github

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/drone/go-scm/scm"
)

const cleanupTimeout = 10 * time.Second

// ValidateCredentials checks read, push, and pull request permissions on a
// GitHub repository without cloning it or leaving behind a pull request.
// This exists so callers can verify a Git configuration on large repositories
// without hitting HTTP timeouts or polluting the repository with closed PRs.
// Without it, callers must clone, commit, push, and open a real validation PR.
func (s *RepositoryService) ValidateCredentials(ctx context.Context, input *scm.ValidateCredentialsInput) (*scm.ValidateCredentialsResult, *scm.Response, error) {
	if input == nil || strings.TrimSpace(input.Repo) == "" {
		return nil, nil, fmt.Errorf("repository is required")
	}

	result := &scm.ValidateCredentialsResult{
		CanRead:   scm.PermissionUnknown,
		CanPush:   scm.PermissionUnknown,
		CanOpenPR: scm.PermissionUnknown,
	}

	repository, res, err := s.Find(ctx, input.Repo)
	if err != nil {
		if res != nil && (res.Status == http.StatusUnauthorized || res.Status == http.StatusForbidden || res.Status == http.StatusNotFound) {
			result.CanRead = scm.PermissionNo
		}
		return result, res, err
	}
	result.CanRead = scm.PermissionYes
	result.DefaultBranch = repository.Branch

	targetBranch := strings.TrimSpace(input.BaseBranch)
	if targetBranch == "" {
		targetBranch = repository.Branch
	}
	if targetBranch == "" {
		return result, res, nil
	}

	baseRef, refRes, err := s.client.Git.FindBranch(ctx, input.Repo, targetBranch)
	if err != nil {
		if refRes != nil && refRes.Status == http.StatusNotFound {
			return result, refRes, nil
		}
		return result, refRes, err
	}
	result.BaseBranchFound = true

	tempBranch := s.uniqueTempBranch(ctx, input.Repo, input.TempBranch)
	canPush, deleteErr, pushRes, err := s.probePush(ctx, input.Repo, tempBranch, baseRef.Sha)
	if err != nil {
		return result, pushRes, err
	}
	result.CanPush = canPush
	result.DeleteErr = deleteErr
	if canPush == scm.PermissionNo {
		return result, pushRes, nil
	}

	if !input.CheckPullRequest {
		return result, pushRes, nil
	}

	canOpenPR, prRes := s.probePullRequest(ctx, input.Repo, targetBranch)
	result.CanOpenPR = canOpenPR
	if canOpenPR == scm.PermissionYes {
		return result, pushRes, nil
	}
	return result, prRes, nil
}

// uniqueTempBranch returns a branch name that does not already exist on the
// remote so the push probe never modifies or deletes an existing branch.
func (s *RepositoryService) uniqueTempBranch(ctx context.Context, repo, preferred string) string {
	candidate := strings.TrimSpace(preferred)
	if candidate == "" {
		return "stackgen-validate-" + randomHex(8)
	}
	if _, _, err := s.client.Git.FindBranch(ctx, repo, candidate); err == nil {
		return candidate + "-" + randomHex(6)
	}
	return candidate
}

// probePush creates a temporary branch at baseSHA via Git.CreateBranch and
// deletes it immediately.
func (s *RepositoryService) probePush(ctx context.Context, repo, branch, baseSHA string) (scm.PermissionStatus, error, *scm.Response, error) {
	res, err := s.client.Git.CreateBranch(ctx, repo, &scm.ReferenceInput{
		Name: branch,
		Sha:  baseSHA,
	})
	if err != nil {
		if res != nil && (res.Status == http.StatusUnauthorized || res.Status == http.StatusForbidden) {
			return scm.PermissionNo, nil, res, nil
		}
		return scm.PermissionUnknown, nil, res, err
	}

	deleteErr := s.deleteTempBranch(ctx, repo, branch)
	return scm.PermissionYes, deleteErr, res, nil
}

// deleteTempBranch removes the temporary branch created by probePush using a
// detached context so cleanup still runs if the caller cancels the request.
func (s *RepositoryService) deleteTempBranch(ctx context.Context, repo, branch string) error {
	cleanCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
	defer cancel()

	path := fmt.Sprintf("repos/%s/git/refs/heads/%s", repo, strings.TrimPrefix(branch, "refs/heads/"))
	_, err := s.client.do(cleanCtx, http.MethodDelete, path, nil, nil)
	if err != nil {
		return fmt.Errorf("delete temporary branch %q: %w", branch, err)
	}
	return nil
}

// probePullRequest sends a create-PR request from a non-existent source branch
// to targetBranch. A 401/403 means the token cannot create PRs; a 400/404/422
// means the token passed authorization and failed only because the source
// branch does not exist. If a PR is unexpectedly created, it is closed
// immediately.
func (s *RepositoryService) probePullRequest(ctx context.Context, repo, targetBranch string) (scm.PermissionStatus, *scm.Response) {
	probeBranch := "stackgen-probe-" + randomHex(8)
	created, res, err := s.client.PullRequests.Create(ctx, repo, &scm.PullRequestInput{
		Title:  "[skip ci] StackGen permission check",
		Body:   "Permission probe",
		Source: probeBranch,
		Target: targetBranch,
	})
	if err == nil {
		if created != nil && created.Number > 0 {
			cleanCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
			defer cancel()
			_, _ = s.client.PullRequests.Close(cleanCtx, repo, created.Number)
		}
		return scm.PermissionYes, res
	}
	if res == nil {
		return scm.PermissionUnknown, nil
	}
	switch res.Status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return scm.PermissionNo, res
	case http.StatusBadRequest, http.StatusNotFound, http.StatusUnprocessableEntity:
		return scm.PermissionYes, res
	default:
		return scm.PermissionUnknown, res
	}
}

func randomHex(n int) string {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(buf)
}
