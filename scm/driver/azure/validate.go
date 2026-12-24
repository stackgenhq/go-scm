// Copyright 2026 StackGen Inc. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package azure

import (
	"context"
	"fmt"
	"net/url"

	"github.com/drone/go-scm/scm"
	"github.com/drone/go-scm/scm/driver/internal/credcheck"
)

// ValidateCredentials checks read, push, and pull request permissions on an
// Azure DevOps repository without cloning it or leaving behind a pull request.
// Without it, callers must clone, push, and open a real pull request, which
// times out on large repositories.
func (s *RepositoryService) ValidateCredentials(ctx context.Context, input *scm.ValidateCredentialsInput) (*scm.ValidateCredentialsResult, *scm.Response, error) {
	if s.client.project == "" {
		return nil, nil, ProjectRequiredError()
	}
	checker := &credcheck.Checker{
		Repositories: s,
		Branches:     &credentialBranches{&gitService{s.client}},
		PullRequests: s.client.PullRequests,
	}
	return checker.Validate(ctx, input)
}

// credentialBranches adapts gitService to credcheck.Branches.
type credentialBranches struct {
	git *gitService
}

// FindBranch filters on the server, so that a large repository does not return
// every ref. The filter is a substring match that also returns tags, so the full
// path is compared.
func (b *credentialBranches) FindBranch(ctx context.Context, repo, name string) (*scm.Reference, *scm.Response, error) {
	refs, res, err := b.git.ListBranchesV2(ctx, repo, scm.BranchListOptions{SearchTerm: url.QueryEscape(name)})
	if err != nil {
		return nil, res, err
	}
	path := scm.ExpandRef(name, "refs/heads")
	for _, ref := range refs {
		if ref.Path == path {
			return ref, res, nil
		}
	}
	return nil, res, nil
}

// CreateBranch reports a refused update, which gitService.CreateBranch does not.
func (b *credentialBranches) CreateBranch(ctx context.Context, repo string, branch *scm.ReferenceInput) (*scm.Response, error) {
	return b.updateRef(ctx, repo, branch.Name, scm.EmptyCommit, branch.Sha)
}

// DeleteBranch deletes the branch if it still points at branch.Sha.
func (b *credentialBranches) DeleteBranch(ctx context.Context, repo string, branch *scm.ReferenceInput) error {
	_, err := b.updateRef(ctx, repo, branch.Name, branch.Sha, scm.EmptyCommit)
	return err
}

// updateRef reads the result in the body, because Azure DevOps answers HTTP 200
// even when it refuses the update.
func (b *credentialBranches) updateRef(ctx context.Context, repo, name, oldSha, newSha string) (*scm.Response, error) {
	out := new(refUpdateResult)
	res, err := b.git.updateRef(ctx, repo, name, oldSha, newSha, out)
	if err != nil {
		return res, err
	}
	if len(out.Value) == 0 {
		return res, fmt.Errorf("%w: empty result", credcheck.ErrDenied)
	}
	if !out.Value[0].Success {
		return res, fmt.Errorf("%w: %s", credcheck.ErrDenied, out.Value[0].UpdateStatus)
	}
	return res, nil
}

type refUpdateResult struct {
	Value []struct {
		Success      bool   `json:"success"`
		UpdateStatus string `json:"updateStatus"`
	} `json:"value"`
}
