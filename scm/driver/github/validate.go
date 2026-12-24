// Copyright 2026 StackGen Inc. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package github

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/drone/go-scm/scm"
	"github.com/drone/go-scm/scm/driver/internal/credcheck"
)

// ValidateCredentials checks read, push, and pull request permissions on a
// GitHub repository without cloning it or leaving behind a pull request.
// Without it, callers must clone, push, and open a real pull request, which
// times out on large repositories.
//
// It does not use FindPerms: for a fine-grained token, GitHub reports the
// permissions of the user there, not those of the token.
func (s *RepositoryService) ValidateCredentials(ctx context.Context, input *scm.ValidateCredentialsInput) (*scm.ValidateCredentialsResult, *scm.Response, error) {
	checker := &credcheck.Checker{
		Repositories: s,
		Provider:     &credentialProvider{&gitService{s.client}},
		PullRequests: s.client.PullRequests,
	}
	return checker.Validate(ctx, input)
}

// credentialProvider adapts gitService, whose CreateBranch is used as is, to
// credcheck.Provider.
type credentialProvider struct {
	*gitService
}

// FindBranch reports a missing branch as nil. GitHub redirects the old name of a
// renamed branch to the new one, so the name is compared.
func (b *credentialProvider) FindBranch(ctx context.Context, repo, name string) (*scm.Reference, *scm.Response, error) {
	ref, res, err := b.gitService.FindBranch(ctx, repo, escapeBranch(name))
	if res != nil && res.Status == http.StatusNotFound {
		return nil, res, nil
	}
	if err != nil {
		return nil, res, err
	}
	if ref.Name != name {
		return nil, res, nil
	}
	return ref, res, nil
}

// DeleteBranch deletes the branch.
func (b *credentialProvider) DeleteBranch(ctx context.Context, repo string, branch *scm.ReferenceInput) error {
	path := fmt.Sprintf("repos/%s/git/refs/heads/%s", repo, escapeBranch(branch.Name))
	_, err := b.client.do(ctx, http.MethodDelete, path, nil, nil)
	return err
}

// RejectedMissingSource matches the validation error GitHub returns for an
// unknown head branch.
func (b *credentialProvider) RejectedMissingSource(err error) bool {
	var apiErr *Error
	if !errors.As(err, &apiErr) {
		return false
	}
	for _, detail := range apiErr.Errors {
		if detail.Field == "head" && detail.Code == "invalid" {
			return true
		}
	}
	return false
}

// escapeBranch escapes a branch name for use in a path and keeps its slashes.
// Unescaped, a name such as "a#b" would address the branch "a".
func escapeBranch(name string) string {
	return strings.ReplaceAll(url.PathEscape(name), "%2F", "/")
}
