// Copyright 2026 StackGen Inc. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package github

import (
	"context"
	"net/http"
	"testing"

	"github.com/drone/go-scm/scm"
	"github.com/google/go-cmp/cmp"
	"github.com/h2non/gock"
)

const (
	testRepoPath = "/repos/acme/infra"
	testSha      = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
)

func mockGet(path string, status int, body any) {
	gock.New("https://api.github.com").Get(testRepoPath + path + "$").Reply(status).JSON(body)
}

func mockRepo() {
	mockGet("", http.StatusOK, map[string]any{"id": 1, "name": "infra", "default_branch": "main"})
}

func mockBranch(name string) {
	mockGet("/branches/"+name, http.StatusOK, map[string]any{"name": name, "commit": map[string]any{"sha": testSha}})
}

func mockNoBranch(name string) {
	mockGet("/branches/"+name, http.StatusNotFound, map[string]any{"message": "Branch not found"})
}

func mockCreateRef(status int) {
	gock.New("https://api.github.com").Post(testRepoPath + "/git/refs").Reply(status).JSON(map[string]any{})
}

func mockDeleteRef(name string, status int) {
	gock.New("https://api.github.com").Delete(testRepoPath + "/git/refs/heads/" + name + "$").Reply(status).JSON(map[string]any{})
}

func mockPull(status int, body any) {
	gock.New("https://api.github.com").Post(testRepoPath + "/pulls").Reply(status).JSON(body)
}

// missingHead is the response captured from the provider for a source branch that
// does not exist.
var missingHead = map[string]any{
	"message": "Validation Failed",
	"errors":  []map[string]any{{"resource": "PullRequest", "field": "head", "code": "invalid"}},
}

func TestValidateCredentials(t *testing.T) {
	const yes, no, unknown = scm.PermissionYes, scm.PermissionNo, scm.PermissionUnknown
	readable := scm.ValidateCredentialsResult{CanRead: yes, CanPush: unknown, CanOpenPR: unknown, DefaultBranch: "main", BaseBranchFound: true}
	with := func(push, pr scm.PermissionStatus) scm.ValidateCredentialsResult {
		out := readable
		out.CanPush, out.CanOpenPR = push, pr
		return out
	}
	missingBase := readable
	missingBase.BaseBranchFound = false

	tests := []struct {
		name          string
		input         scm.ValidateCredentialsInput
		mock          func()
		want          scm.ValidateCredentialsResult
		wantErr       bool
		wantDeleteErr bool
	}{
		{
			name:  "full access",
			input: scm.ValidateCredentialsInput{TempBranch: "feature/probe", CheckPullRequest: true},
			mock: func() {
				mockRepo()
				mockBranch("main")
				mockNoBranch("feature/probe")
				mockCreateRef(http.StatusCreated)
				mockDeleteRef("feature/probe", http.StatusNoContent)
				mockPull(http.StatusUnprocessableEntity, missingHead)
			},
			want: with(yes, yes),
		},
		{
			name:  "no pull request permission",
			input: scm.ValidateCredentialsInput{CheckPullRequest: true},
			mock: func() {
				mockRepo()
				mockBranch("main")
				mockCreateRef(http.StatusCreated)
				mockDeleteRef("stackgen-validate-[0-9a-f]+", http.StatusNoContent)
				mockPull(http.StatusForbidden, map[string]any{})
			},
			want: with(yes, no),
		},
		{
			name:  "generic pull request 404",
			input: scm.ValidateCredentialsInput{CheckPullRequest: true},
			mock: func() {
				mockRepo()
				mockBranch("main")
				mockCreateRef(http.StatusCreated)
				mockDeleteRef("stackgen-validate-[0-9a-f]+", http.StatusNoContent)
				mockPull(http.StatusNotFound, map[string]any{"message": "Not Found"})
			},
			want: with(yes, unknown),
		},
		{
			name:  "unrelated pull request 422",
			input: scm.ValidateCredentialsInput{CheckPullRequest: true},
			mock: func() {
				mockRepo()
				mockBranch("main")
				mockCreateRef(http.StatusCreated)
				mockDeleteRef("stackgen-validate-[0-9a-f]+", http.StatusNoContent)
				mockPull(http.StatusUnprocessableEntity, map[string]any{"message": "Validation Failed", "errors": []map[string]any{{"field": "base", "code": "invalid"}}})
			},
			want: with(yes, unknown),
		},
		{
			name:  "pull request errors sent as strings",
			input: scm.ValidateCredentialsInput{CheckPullRequest: true},
			mock: func() {
				mockRepo()
				mockBranch("main")
				mockCreateRef(http.StatusCreated)
				mockDeleteRef("stackgen-validate-[0-9a-f]+", http.StatusNoContent)
				mockPull(http.StatusUnprocessableEntity, map[string]any{"message": "Validation Failed", "errors": []string{"No commits between main and probe"}})
			},
			want: with(yes, unknown),
		},
		{
			name:  "no push permission",
			input: scm.ValidateCredentialsInput{CheckPullRequest: true},
			mock: func() {
				mockRepo()
				mockBranch("main")
				mockCreateRef(http.StatusForbidden)
			},
			want: with(no, unknown),
		},
		{
			name:  "existing temp branch is left alone",
			input: scm.ValidateCredentialsInput{TempBranch: "probe"},
			mock: func() {
				mockRepo()
				mockBranch("main")
				mockBranch("probe")
				mockCreateRef(http.StatusCreated)
				mockDeleteRef("probe-[0-9a-f]+", http.StatusNoContent)
			},
			want: with(yes, unknown),
		},
		{
			name: "failed cleanup is recorded",
			mock: func() {
				mockRepo()
				mockBranch("main")
				mockCreateRef(http.StatusCreated)
				mockDeleteRef("stackgen-validate-[0-9a-f]+", http.StatusInternalServerError)
			},
			want:          with(yes, unknown),
			wantDeleteErr: true,
		},
		{
			name:  "missing base branch",
			input: scm.ValidateCredentialsInput{BaseBranch: "gone"},
			mock: func() {
				mockRepo()
				mockNoBranch("gone")
			},
			want: missingBase,
		},
		{
			name:  "renamed base branch",
			input: scm.ValidateCredentialsInput{BaseBranch: "old"},
			mock: func() {
				mockRepo()
				mockGet("/branches/old", http.StatusOK, map[string]any{"name": "main"})
			},
			want: missingBase,
		},
		{
			name: "bad token",
			mock: func() {
				mockGet("", http.StatusUnauthorized, map[string]any{"message": "Bad credentials"})
			},
			want:    scm.ValidateCredentialsResult{CanRead: no, CanPush: unknown, CanOpenPR: unknown},
			wantErr: true,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			defer gock.Off()
			test.mock()
			test.input.Repo = "acme/infra"

			got, _, err := NewDefault().Repositories.(scm.CredentialValidator).ValidateCredentials(context.Background(), &test.input)
			if (err != nil) != test.wantErr {
				t.Fatalf("want error %v, got %v", test.wantErr, err)
			}
			if (got.DeleteErr != nil) != test.wantDeleteErr {
				t.Fatalf("want delete error %v, got %v", test.wantDeleteErr, got.DeleteErr)
			}
			got.DeleteErr = nil
			if diff := cmp.Diff(*got, test.want); diff != "" {
				t.Error(diff)
			}
			if !gock.IsDone() {
				t.Error("not every expected request was made")
			}
		})
	}
}

func TestEscapeBranch(t *testing.T) {
	if got, want := escapeBranch("feature/a#b?c"), "feature/a%23b%3Fc"; got != want {
		t.Errorf("want %q, got %q", want, got)
	}
}
