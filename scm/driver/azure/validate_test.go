// Copyright 2026 StackGen Inc. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package azure

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/drone/go-scm/scm"
	"github.com/h2non/gock"
)

func mockRepoFind(defaultBranch string) {
	gock.New("https://dev.azure.com").
		Get("/myorg/myproj/_apis/git/repositories/myrepo$").
		MatchParam("api-version", "6.0").
		Reply(200).
		JSON(map[string]any{
			"id":            "repo-1",
			"name":          "myrepo",
			"defaultBranch": "refs/heads/" + defaultBranch,
		})
}

// mockRefs answers a filtered ref lookup with the given ref paths.
func mockRefs(filter string, paths ...string) {
	refs := []map[string]any{}
	for _, path := range paths {
		refs = append(refs, map[string]any{"name": path, "objectId": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"})
	}
	gock.New("https://dev.azure.com").
		Get("/myorg/myproj/_apis/git/repositories/myrepo/refs").
		MatchParam("filterContains", "^"+filter+"$").
		Reply(200).
		JSON(map[string]any{"count": len(refs), "value": refs})
}

func TestValidateCredentialsFullAccess(t *testing.T) {
	defer gock.Off()
	mockRepoFind("main")

	mockRefs("main", "refs/heads/main")
	mockRefs("stackgen_val")

	// Create temporary branch
	gock.New("https://dev.azure.com").
		Post("/myorg/myproj/_apis/git/repositories/myrepo/refs").
		MatchParam("api-version", "6.0").
		Reply(200).
		JSON(map[string]any{
			"count": 1,
			"value": []map[string]any{
				{"name": "refs/heads/stackgen_val", "success": true, "updateStatus": "succeeded"},
			},
		})

	// Delete temporary branch
	gock.New("https://dev.azure.com").
		Post("/myorg/myproj/_apis/git/repositories/myrepo/refs").
		MatchParam("api-version", "6.0").
		Reply(200).
		JSON(map[string]any{
			"count": 1,
			"value": []map[string]any{
				{"name": "refs/heads/stackgen_val", "success": true, "updateStatus": "succeeded"},
			},
		})

	// PR probe with non-existent source branch -> 400 means authorized
	gock.New("https://dev.azure.com").
		Post("/myorg/myproj/_apis/git/repositories/myrepo/pullrequests").
		MatchParam("api-version", "6.0").
		Reply(400).
		JSON(missingSourceBody)

	client := NewDefault("myorg", "myproj")
	got, _, err := client.Repositories.(scm.CredentialValidator).ValidateCredentials(context.Background(), &scm.ValidateCredentialsInput{
		Repo:             "myrepo",
		BaseBranch:       "main",
		TempBranch:       "stackgen_val",
		CheckPullRequest: true,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.CanRead != scm.PermissionYes || got.CanPush != scm.PermissionYes || got.CanOpenPR != scm.PermissionYes {
		t.Fatalf("expected all yes, got %+v", got)
	}
	if !got.BaseBranchFound || got.DefaultBranch != "main" {
		t.Fatalf("expected BaseBranchFound=true DefaultBranch=main, got %+v", got)
	}
	if got.DeleteErr != nil {
		t.Fatalf("expected nil DeleteErr, got %v", got.DeleteErr)
	}
	if !gock.IsDone() {
		t.Fatalf("expected all mocks to be called")
	}
}

func TestValidateCredentialsReadOnlyHTTP200UpdateFailure(t *testing.T) {
	defer gock.Off()
	mockRepoFind("main")

	mockRefs("main", "refs/heads/main")
	mockRefs("stackgen_val")

	// Azure DevOps returns HTTP 200 with success=false for read-only tokens
	gock.New("https://dev.azure.com").
		Post("/myorg/myproj/_apis/git/repositories/myrepo/refs").
		MatchParam("api-version", "6.0").
		Reply(200).
		JSON(map[string]any{
			"count": 1,
			"value": []map[string]any{
				{"name": "refs/heads/stackgen_val", "success": false, "updateStatus": "writePermissionRequired"},
			},
		})

	client := NewDefault("myorg", "myproj")
	got, _, err := client.Repositories.(scm.CredentialValidator).ValidateCredentials(context.Background(), &scm.ValidateCredentialsInput{
		Repo:             "myrepo",
		BaseBranch:       "main",
		TempBranch:       "stackgen_val",
		CheckPullRequest: true,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.CanRead != scm.PermissionYes {
		t.Fatalf("expected CanRead=yes, got %s", got.CanRead)
	}
	if got.CanPush != scm.PermissionNo {
		t.Fatalf("expected CanPush=no, got %s", got.CanPush)
	}
	if got.CanOpenPR != scm.PermissionUnknown {
		t.Fatalf("expected CanOpenPR=unknown when push fails, got %s", got.CanOpenPR)
	}
}

func TestValidateCredentialsPushOnlyNoPRPermission(t *testing.T) {
	defer gock.Off()
	mockRepoFind("main")

	mockRefs("main", "refs/heads/main")
	mockRefs("stackgen_val")

	gock.New("https://dev.azure.com").
		Post("/myorg/myproj/_apis/git/repositories/myrepo/refs").
		MatchParam("api-version", "6.0").
		Reply(200).
		JSON(map[string]any{
			"count": 1,
			"value": []map[string]any{
				{"name": "refs/heads/stackgen_val", "success": true, "updateStatus": "succeeded"},
			},
		})

	gock.New("https://dev.azure.com").
		Post("/myorg/myproj/_apis/git/repositories/myrepo/refs").
		MatchParam("api-version", "6.0").
		Reply(200).
		JSON(map[string]any{
			"count": 1,
			"value": []map[string]any{
				{"name": "refs/heads/stackgen_val", "success": true, "updateStatus": "succeeded"},
			},
		})

	gock.New("https://dev.azure.com").
		Post("/myorg/myproj/_apis/git/repositories/myrepo/pullrequests").
		MatchParam("api-version", "6.0").
		Reply(http.StatusForbidden).
		JSON(map[string]any{
			"message": "TF401027: You need the Git 'PullRequestContribute' permission.",
		})

	client := NewDefault("myorg", "myproj")
	got, _, err := client.Repositories.(scm.CredentialValidator).ValidateCredentials(context.Background(), &scm.ValidateCredentialsInput{
		Repo:             "myrepo",
		BaseBranch:       "main",
		TempBranch:       "stackgen_val",
		CheckPullRequest: true,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.CanRead != scm.PermissionYes || got.CanPush != scm.PermissionYes || got.CanOpenPR != scm.PermissionNo {
		t.Fatalf("expected read=yes push=yes pr=no, got %+v", got)
	}
}

func TestValidateCredentialsDirectPushSkipsPRProbe(t *testing.T) {
	defer gock.Off()
	mockRepoFind("main")

	mockRefs("main", "refs/heads/main")
	mockRefs("stackgen_val")

	gock.New("https://dev.azure.com").
		Post("/myorg/myproj/_apis/git/repositories/myrepo/refs").
		MatchParam("api-version", "6.0").
		Times(2).
		Reply(200).
		JSON(map[string]any{
			"count": 1,
			"value": []map[string]any{
				{"name": "refs/heads/stackgen_val", "success": true, "updateStatus": "succeeded"},
			},
		})

	client := NewDefault("myorg", "myproj")
	got, _, err := client.Repositories.(scm.CredentialValidator).ValidateCredentials(context.Background(), &scm.ValidateCredentialsInput{
		Repo:             "myrepo",
		BaseBranch:       "main",
		TempBranch:       "stackgen_val",
		CheckPullRequest: false,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.CanPush != scm.PermissionYes || got.CanOpenPR != scm.PermissionUnknown {
		t.Fatalf("expected push=yes pr=unknown, got %+v", got)
	}
}

func TestValidateCredentialsEmptyBaseBranchResolvesDefault(t *testing.T) {
	defer gock.Off()

	mockRefs("trunk", "refs/heads/trunk")
	mockRefs("stackgen_val")

	gock.New("https://dev.azure.com").
		Get("/myorg/myproj/_apis/git/repositories/myrepo$").
		MatchParam("api-version", "6.0").
		Reply(200).
		JSON(map[string]any{
			"id":            "myrepo",
			"name":          "myrepo",
			"defaultBranch": "refs/heads/trunk",
		})

	gock.New("https://dev.azure.com").
		Post("/myorg/myproj/_apis/git/repositories/myrepo/refs").
		MatchParam("api-version", "6.0").
		Times(2).
		Reply(200).
		JSON(map[string]any{
			"count": 1,
			"value": []map[string]any{
				{"name": "refs/heads/stackgen_val", "success": true, "updateStatus": "succeeded"},
			},
		})

	client := NewDefault("myorg", "myproj")
	got, _, err := client.Repositories.(scm.CredentialValidator).ValidateCredentials(context.Background(), &scm.ValidateCredentialsInput{
		Repo:             "myrepo",
		BaseBranch:       "",
		TempBranch:       "stackgen_val",
		CheckPullRequest: false,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !got.BaseBranchFound || got.DefaultBranch != "trunk" || got.CanPush != scm.PermissionYes {
		t.Fatalf("expected default branch trunk with push=yes, got %+v", got)
	}
}

func TestValidateCredentialsUnauthorized(t *testing.T) {
	defer gock.Off()

	gock.New("https://dev.azure.com").
		Get("/myorg/myproj/_apis/git/repositories/myrepo$").
		MatchParam("api-version", "6.0").
		Reply(http.StatusUnauthorized).
		JSON(map[string]any{"message": "TF400813: Unauthorized"})

	client := NewDefault("myorg", "myproj")
	got, res, err := client.Repositories.(scm.CredentialValidator).ValidateCredentials(context.Background(), &scm.ValidateCredentialsInput{
		Repo:       "myrepo",
		BaseBranch: "main",
	})
	if err == nil {
		t.Fatalf("expected error on 401")
	}
	if res == nil || res.Status != http.StatusUnauthorized {
		t.Fatalf("expected 401 response, got %+v", res)
	}
	if got.CanRead != scm.PermissionNo {
		t.Fatalf("expected CanRead=no, got %s", got.CanRead)
	}
}

func TestValidateCredentialsInvalidTokenHTTP203(t *testing.T) {
	defer gock.Off()

	// Azure DevOps answers an invalid PAT with 203 and an HTML sign-in page.
	gock.New("https://dev.azure.com").
		Get("/myorg/myproj/_apis/git/repositories/myrepo$").
		MatchParam("api-version", "6.0").
		Reply(http.StatusNonAuthoritativeInfo).
		Type("text/html").
		BodyString("<html><head><title>Sign in</title></head><body>Sign in</body></html>")

	client := NewDefault("myorg", "myproj")
	got, res, err := client.Repositories.(scm.CredentialValidator).ValidateCredentials(context.Background(), &scm.ValidateCredentialsInput{
		Repo:       "myrepo",
		BaseBranch: "main",
	})
	if err == nil {
		t.Fatalf("expected error on 203")
	}
	if res == nil || res.Status != http.StatusNonAuthoritativeInfo {
		t.Fatalf("expected 203 response, got %+v", res)
	}
	if got.CanRead != scm.PermissionNo {
		t.Fatalf("expected CanRead=no, got %s", got.CanRead)
	}
}

func TestValidateCredentialsProjectRequired(t *testing.T) {
	client := NewDefault("myorg", "")
	_, _, err := client.Repositories.(scm.CredentialValidator).ValidateCredentials(context.Background(), &scm.ValidateCredentialsInput{
		Repo: "myrepo",
	})
	if err == nil {
		t.Fatalf("expected project required error")
	}
}

func TestValidateCredentialsDeleteFailureRecorded(t *testing.T) {
	defer gock.Off()
	mockRepoFind("main")

	mockRefs("main", "refs/heads/main")
	mockRefs("stackgen_val")

	gock.New("https://dev.azure.com").
		Post("/myorg/myproj/_apis/git/repositories/myrepo/refs").
		MatchParam("api-version", "6.0").
		Reply(200).
		JSON(map[string]any{
			"count": 1,
			"value": []map[string]any{
				{"name": "refs/heads/stackgen_val", "success": true, "updateStatus": "succeeded"},
			},
		})

	gock.New("https://dev.azure.com").
		Post("/myorg/myproj/_apis/git/repositories/myrepo/refs").
		MatchParam("api-version", "6.0").
		Reply(200).
		JSON(map[string]any{
			"count": 1,
			"value": []map[string]any{
				{"name": "refs/heads/stackgen_val", "success": false, "updateStatus": "rejectedByPolicy"},
			},
		})

	client := NewDefault("myorg", "myproj")
	got, _, err := client.Repositories.(scm.CredentialValidator).ValidateCredentials(context.Background(), &scm.ValidateCredentialsInput{
		Repo:             "myrepo",
		BaseBranch:       "main",
		TempBranch:       "stackgen_val",
		CheckPullRequest: false,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.CanPush != scm.PermissionYes {
		t.Fatalf("expected CanPush=yes, got %s", got.CanPush)
	}
	if got.DeleteErr == nil {
		t.Fatalf("expected DeleteErr to be recorded")
	}
}

func TestValidateCredentialsKeepsExistingTempBranch(t *testing.T) {
	defer gock.Off()
	mockRepoFind("main")
	mockRefs("main", "refs/heads/main")
	mockRefs("stackgen_val", "refs/heads/stackgen_val")

	// Both the create and the delete must use a suffixed name.
	gock.New("https://dev.azure.com").
		Post("/myorg/myproj/_apis/git/repositories/myrepo/refs").
		BodyString(`"name":"refs/heads/stackgen_val-[0-9a-f]+"`).
		Times(2).
		Reply(200).
		JSON(map[string]any{"value": []map[string]any{{"success": true, "updateStatus": "succeeded"}}})

	client := NewDefault("myorg", "myproj")
	got, _, err := client.Repositories.(scm.CredentialValidator).ValidateCredentials(context.Background(), &scm.ValidateCredentialsInput{
		Repo:       "myrepo",
		TempBranch: "stackgen_val",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.CanPush != scm.PermissionYes || got.DeleteErr != nil || !gock.IsDone() {
		t.Fatalf("expected a suffixed branch to be created and deleted, got %+v", got)
	}
}

func TestValidateCredentialsIgnoresTagAndPartialMatches(t *testing.T) {
	defer gock.Off()
	mockRepoFind("trunk")
	mockRefs("main", "refs/tags/main", "refs/heads/main-old")

	client := NewDefault("myorg", "myproj")
	got, _, err := client.Repositories.(scm.CredentialValidator).ValidateCredentials(context.Background(), &scm.ValidateCredentialsInput{
		Repo:       "myrepo",
		BaseBranch: "main",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.CanRead != scm.PermissionYes || got.BaseBranchFound || got.CanPush != scm.PermissionUnknown {
		t.Fatalf("expected the base branch to be missing, got %+v", got)
	}
}

var missingSourceBody = map[string]any{
	"typeKey": "GitPullRequestCannotBeActivated",
	"message": "TF401398: The pull request cannot be activated because the source and/or the target branch no longer exists, or the requested refs are not branches",
}

// mockRefUpdate answers one ref update whose branch name matches name.
func mockRefUpdate(name, status string) {
	gock.New("https://dev.azure.com").
		Post("/myorg/myproj/_apis/git/repositories/myrepo/refs").
		BodyString(`"name":"refs/heads/` + name + `"`).
		Reply(200).
		JSON(map[string]any{"value": []map[string]any{{"success": status == "succeeded", "updateStatus": status}}})
}

func validateFullCheck(t *testing.T) (*scm.ValidateCredentialsResult, error) {
	t.Helper()
	got, _, err := NewDefault("myorg", "myproj").Repositories.(scm.CredentialValidator).ValidateCredentials(context.Background(), &scm.ValidateCredentialsInput{
		Repo:             "myrepo",
		BaseBranch:       "main",
		TempBranch:       "stackgen_val",
		CheckPullRequest: true,
	})
	return got, err
}

func mockReadableRepo() {
	mockRepoFind("main")
	mockRefs("main", "refs/heads/main")
	mockRefs("stackgen_val")
}

func TestValidateCredentialsRefusedPush(t *testing.T) {
	tests := []struct {
		status  string
		want    scm.PermissionStatus
		wantErr bool
	}{
		{status: "writePermissionRequired", want: scm.PermissionNo},
		{status: "createBranchPermissionRequired", want: scm.PermissionNo},
		{status: "rejectedByPolicy", want: scm.PermissionUnknown, wantErr: true},
		{status: "locked", want: scm.PermissionUnknown, wantErr: true},
		{status: "invalidRefName", want: scm.PermissionUnknown, wantErr: true},
	}
	for _, test := range tests {
		t.Run(test.status, func(t *testing.T) {
			defer gock.Off()
			mockReadableRepo()
			mockRefUpdate("stackgen_val", test.status)

			got, err := validateFullCheck(t)
			if (err != nil) != test.wantErr {
				t.Fatalf("want error %v, got %v", test.wantErr, err)
			}
			if test.wantErr && !strings.Contains(err.Error(), test.status) {
				t.Fatalf("want the Azure status in the error, got %v", err)
			}
			if got.CanPush != test.want || !gock.IsDone() {
				t.Fatalf("want push=%s, got %+v", test.want, got)
			}
		})
	}
}

func TestValidateCredentialsEmptyUpdateResult(t *testing.T) {
	defer gock.Off()
	mockReadableRepo()
	gock.New("https://dev.azure.com").
		Post("/myorg/myproj/_apis/git/repositories/myrepo/refs").
		Reply(200).
		JSON(map[string]any{"count": 0, "value": []map[string]any{}})

	got, err := validateFullCheck(t)
	if err == nil || got.CanPush != scm.PermissionUnknown {
		t.Fatalf("want an inconclusive push with an error, got %+v, %v", got, err)
	}
}

func TestValidateCredentialsRetriesLostRace(t *testing.T) {
	defer gock.Off()
	mockReadableRepo()
	mockRefUpdate("stackgen_val", "staleOldObjectId")
	mockRefUpdate("stackgen_val-[0-9a-f]+", "succeeded")
	mockRefUpdate("stackgen_val-[0-9a-f]+", "succeeded")
	gock.New("https://dev.azure.com").
		Post("/myorg/myproj/_apis/git/repositories/myrepo/pullrequests").
		Reply(400).
		JSON(missingSourceBody)

	got, err := validateFullCheck(t)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.CanPush != scm.PermissionYes || got.CanOpenPR != scm.PermissionYes || got.DeleteErr != nil || !gock.IsDone() {
		t.Fatalf("want the retry to pass, got %+v", got)
	}
}

func TestValidateCredentialsGivesUpAfterSecondConflict(t *testing.T) {
	defer gock.Off()
	mockReadableRepo()
	mockRefUpdate("stackgen_val", "staleOldObjectId")
	mockRefUpdate("stackgen_val-[0-9a-f]+", "staleOldObjectId")

	got, err := validateFullCheck(t)
	if err == nil || got.CanPush != scm.PermissionUnknown || !gock.IsDone() {
		t.Fatalf("want an inconclusive push with an error, got %+v, %v", got, err)
	}
}

func TestValidateCredentialsUnrelatedPullRequestErrors(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   map[string]any
	}{
		{name: "generic 404", status: 404, body: map[string]any{"message": "Page not found"}},
		{name: "repository not found", status: 404, body: map[string]any{"typeKey": "GitRepositoryNotFoundException", "message": "TF401019"}},
		{name: "unrelated 400", status: 400, body: map[string]any{"typeKey": "InvalidArgumentValueException", "message": "Invalid argument value."}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			defer gock.Off()
			mockReadableRepo()
			mockRefUpdate("stackgen_val", "succeeded")
			mockRefUpdate("stackgen_val", "succeeded")
			gock.New("https://dev.azure.com").
				Post("/myorg/myproj/_apis/git/repositories/myrepo/pullrequests").
				Reply(test.status).
				JSON(test.body)

			got, err := validateFullCheck(t)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got.CanOpenPR != scm.PermissionUnknown || !gock.IsDone() {
				t.Fatalf("want pr=unknown, got %+v", got)
			}
		})
	}
}
