// Copyright 2026 StackGen Inc. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package gitlab

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"

	"github.com/drone/go-scm/scm"
	"github.com/drone/go-scm/scm/driver/internal/credcheck"
)

// ValidateCredentials checks read, push, and merge request permissions on a
// GitLab repository without cloning it or leaving behind a merge request.
// Without it, callers must clone, push, and open a real merge request, which
// times out on large repositories.
func (s *repositoryService) ValidateCredentials(ctx context.Context, input *scm.ValidateCredentialsInput) (*scm.ValidateCredentialsResult, *scm.Response, error) {
	checker := &credcheck.Checker{
		Repositories: s,
		Provider:     &credentialProvider{&gitService{s.client}},
		PullRequests: s.client.PullRequests,
	}
	return checker.Validate(ctx, input)
}

// credentialProvider adapts gitService to credcheck.Provider.
type credentialProvider struct {
	*gitService
}

// FindBranch reports a missing branch as nil.
func (b *credentialProvider) FindBranch(ctx context.Context, repo, name string) (*scm.Reference, *scm.Response, error) {
	ref, res, err := b.gitService.FindBranch(ctx, repo, escapeBranch(name))
	if res != nil && res.Status == http.StatusNotFound {
		return nil, res, nil
	}
	if err != nil {
		return nil, res, err
	}
	return ref, res, nil
}

// DeleteBranch deletes the branch.
func (b *credentialProvider) DeleteBranch(ctx context.Context, repo string, branch *scm.ReferenceInput) error {
	path := fmt.Sprintf("api/v4/projects/%s/repository/branches/%s", encode(repo), escapeBranch(branch.Name))
	_, err := b.client.do(ctx, http.MethodDelete, path, nil, nil)
	return err
}

// RejectedMissingSource matches the field error GitLab returns for an unknown
// source branch.
func (b *credentialProvider) RejectedMissingSource(err error) bool {
	var apiErr *Error
	if !errors.As(err, &apiErr) {
		return false
	}
	for _, message := range apiErr.Fields["source_branch"] {
		if message == "does not exist" {
			return true
		}
	}
	return false
}

// escapeBranch escapes a branch name for use in a GitLab path.
// Unescaped, a name such as "a#b" would address the branch "a", and a
// slash would split the path. GitLab expects both encoded.
func escapeBranch(name string) string {
	return url.PathEscape(name)
}
