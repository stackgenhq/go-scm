// Copyright 2026 StackGen Inc. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package bitbucket

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/drone/go-scm/scm"
)

const cleanupTimeout = 10 * time.Second

// ValidateCredentials checks read, push, and pull request permissions on a
// Bitbucket repository without cloning it or leaving behind a pull request.
// This exists so callers can verify a Git configuration on large repositories
// without hitting HTTP timeouts or polluting the repository with closed PRs.
// Without it, callers must clone, commit, push, and open a real validation PR.
func (s *repositoryService) ValidateCredentials(ctx context.Context, input *scm.ValidateCredentialsInput) (*scm.ValidateCredentialsResult, *scm.Response, error) {
	if input == nil || strings.TrimSpace(input.Repo) == "" {
		return nil, nil, fmt.Errorf("repository is required")
	}

	result := &scm.ValidateCredentialsResult{
		CanRead:   scm.PermissionUnknown,
		CanPush:   scm.PermissionUnknown,
		CanOpenPR: scm.PermissionUnknown,
	}

	branches, res, err := s.client.Git.ListBranches(ctx, input.Repo, scm.ListOptions{Size: 100})
	if err != nil {
		if res != nil && (res.Status == http.StatusUnauthorized || res.Status == http.StatusForbidden || res.Status == http.StatusNotFound) {
			result.CanRead = scm.PermissionNo
		}
		return result, res, err
	}
	result.CanRead = scm.PermissionYes

	if len(branches) == 0 {
		return result, res, nil
	}

	targetBranch, baseSHA, res, err := s.resolveBaseBranch(ctx, input.Repo, input.BaseBranch, branches)
	if err != nil {
		return result, res, err
	}
	result.DefaultBranch = targetBranch
	if baseSHA == "" {
		return result, res, nil
	}
	result.BaseBranchFound = true

	tempBranch := uniqueTempBranch(input.TempBranch, branches)
	canPush, deleteErr, pushRes, err := s.probePush(ctx, input.Repo, tempBranch, baseSHA)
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
	return result, prRes, nil
}

func (s *repositoryService) resolveBaseBranch(ctx context.Context, repo, baseBranch string, branches []*scm.Reference) (string, string, *scm.Response, error) {
	target := baseBranch
	if target == "" {
		repository, res, err := s.Find(ctx, repo)
		if err != nil {
			return "", "", res, err
		}
		target = repository.Branch
	}
	for _, b := range branches {
		if b.Name == target {
			return target, b.Sha, nil, nil
		}
	}
	return target, "", nil, nil
}

func (s *repositoryService) probePush(ctx context.Context, repo, branch, baseSHA string) (scm.PermissionStatus, error, *scm.Response, error) {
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

func (s *repositoryService) deleteTempBranch(ctx context.Context, repo, branch string) error {
	cleanCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
	defer cancel()

	path := fmt.Sprintf("2.0/repositories/%s/refs/branches/%s", repo, escapePathSegments(branch))
	res, err := s.client.do(cleanCtx, http.MethodDelete, path, nil, nil)
	if err != nil {
		if res != nil && (res.Status == http.StatusNotFound || res.Status == http.StatusUnprocessableEntity) {
			return nil
		}
		return fmt.Errorf("delete temporary branch %q: %w", branch, err)
	}
	return nil
}

func (s *repositoryService) probePullRequest(ctx context.Context, repo, targetBranch string) (scm.PermissionStatus, *scm.Response) {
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

func escapePathSegments(name string) string {
	segments := strings.Split(name, "/")
	for i, seg := range segments {
		segments[i] = url.PathEscape(seg)
	}
	return strings.Join(segments, "/")
}

func uniqueTempBranch(preferred string, existing []*scm.Reference) string {
	candidate := strings.TrimSpace(preferred)
	if candidate == "" {
		return "stackgen-validate-" + randomHex(8)
	}
	taken := make(map[string]bool, len(existing))
	for _, b := range existing {
		taken[b.Name] = true
	}
	if !taken[candidate] {
		return candidate
	}
	return candidate + "-" + randomHex(6)
}

func randomHex(n int) string {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(buf)
}
