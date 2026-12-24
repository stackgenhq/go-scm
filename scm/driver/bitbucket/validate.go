// Copyright 2026 StackGen Inc. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package bitbucket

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
// Bitbucket repository without cloning it or leaving behind a pull request.
// Without it, callers must clone, push, and open a real pull request, which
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
	path := fmt.Sprintf("2.0/repositories/%s/refs/branches/%s", repo, escapeBranch(branch.Name))
	_, err := b.client.do(ctx, http.MethodDelete, path, nil, nil)
	return err
}

// RejectedMissingSource matches the message Bitbucket returns for an unknown
// source branch.
func (b *credentialProvider) RejectedMissingSource(err error) bool {
	var apiErr *Error
	return errors.As(err, &apiErr) && strings.HasPrefix(apiErr.Data.Message, "source: branch not found")
}

// escapeBranch escapes each path segment of a branch name for Bitbucket's
// refs API. Unescaped, a name such as "a#b" would address the branch "a".
// Slashes stay as path separators because Bitbucket encodes them that way.
func escapeBranch(name string) string {
	segments := strings.Split(name, "/")
	for i, seg := range segments {
		segments[i] = url.PathEscape(seg)
	}
	return strings.Join(segments, "/")
}
