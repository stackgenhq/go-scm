// Copyright 2026 StackGen Inc. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package azure

import (
	"context"
	"net/http"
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
		JSON(map[string]any{
			"message": "TF401181: The source branch does not exist.",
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
