// Copyright 2026 StackGen Inc. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package azure

import (
	"context"
	"errors"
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
		Provider:     &credentialProvider{&gitService{s.client}},
		PullRequests: s.client.PullRequests,
	}
	return checker.Validate(ctx, input)
}

// credentialProvider adapts gitService to credcheck.Provider.
type credentialProvider struct {
	git *gitService
}

// FindBranch filters on the server, so that a large repository does not return
// every ref. The filter is a substring match that also returns tags, so the full
// path is compared.
func (b *credentialProvider) FindBranch(ctx context.Context, repo, name string) (*scm.Reference, *scm.Response, error) {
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
func (b *credentialProvider) CreateBranch(ctx context.Context, repo string, branch *scm.ReferenceInput) (*scm.Response, error) {
	return b.updateRef(ctx, repo, branch.Name, scm.EmptyCommit, branch.Sha)
}

// DeleteBranch deletes the branch if it still points at branch.Sha.
func (b *credentialProvider) DeleteBranch(ctx context.Context, repo string, branch *scm.ReferenceInput) error {
	_, err := b.updateRef(ctx, repo, branch.Name, branch.Sha, scm.EmptyCommit)
	return err
}

// RejectedMissingSource matches TF401398, which Azure DevOps also uses for a
// missing target. The checker has already found the target.
func (b *credentialProvider) RejectedMissingSource(err error) bool {
	var apiErr *Error
	return errors.As(err, &apiErr) && apiErr.TypeKey == "GitPullRequestCannotBeActivated"
}

// updateRef reads the result in the body, because Azure DevOps answers HTTP 200
// even when it refuses the update.
func (b *credentialProvider) updateRef(ctx context.Context, repo, name, oldSha, newSha string) (*scm.Response, error) {
	out := new(refUpdateResult)
	res, err := b.git.updateRef(ctx, repo, name, oldSha, newSha, out)
	if err != nil {
		return res, err
	}
	return res, out.err()
}

type refUpdateResult struct {
	Value []struct {
		Success       bool   `json:"success"`
		UpdateStatus  string `json:"updateStatus"`
		CustomMessage string `json:"customMessage"`
	} `json:"value"`
}

// err explains a refused update. Only a permission status means the caller may
// not push, so that a lock or a policy is not reported as missing access.
func (r *refUpdateResult) err() error {
	if len(r.Value) == 0 {
		return errors.New("branch update returned no result")
	}
	update := r.Value[0]
	if update.Success {
		return nil
	}
	switch update.UpdateStatus {
	case "writePermissionRequired", "createBranchPermissionRequired":
		return fmt.Errorf("%w: %s", credcheck.ErrDenied, update.UpdateStatus)
	case "staleOldObjectId":
		return fmt.Errorf("%w: %s", credcheck.ErrConflict, update.UpdateStatus)
	}
	return fmt.Errorf("branch update refused: %s %s", update.UpdateStatus, update.CustomMessage)
}
