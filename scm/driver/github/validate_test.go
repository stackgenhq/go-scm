// Copyright 2026 StackGen Inc. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package github

import (
	"context"
	"net/http"
	"testing"

	"github.com/drone/go-scm/scm"
	"github.com/h2non/gock"
)

func TestValidateCredentialsFullAccess(t *testing.T) {
	defer gock.Off()

	gock.New("https://api.github.com").
		Get("/repos/octocat/hello-world").
		Reply(200).
		Type("application/json").
		BodyString(`{"id":1,"name":"hello-world","full_name":"octocat/hello-world","default_branch":"main"}`)

	gock.New("https://api.github.com").
		Get("/repos/octocat/hello-world/branches/main").
		Reply(200).
		Type("application/json").
		BodyString(`{"name":"main","commit":{"sha":"abc123"}}`)

	gock.New("https://api.github.com").
		Get("/repos/octocat/hello-world/branches/probe-branch").
		Reply(404).
		Type("application/json").
		BodyString(`{"message":"Branch not found"}`)

	gock.New("https://api.github.com").
		Post("/repos/octocat/hello-world/git/refs").
		Reply(201).
		Type("application/json").
		BodyString(`{"ref":"refs/heads/probe-branch","object":{"sha":"abc123"}}`)

	gock.New("https://api.github.com").
		Delete("/repos/octocat/hello-world/git/refs/heads/probe-branch").
		Reply(204)

	gock.New("https://api.github.com").
		Post("/repos/octocat/hello-world/pulls").
		Reply(422).
		Type("application/json").
		BodyString(`{"message":"Validation Failed","errors":[{"resource":"PullRequest","field":"head","code":"invalid"}]}`)

	client := NewDefault()
	got, res, err := client.Repositories.(scm.CredentialValidator).ValidateCredentials(context.Background(), &scm.ValidateCredentialsInput{
		Repo:             "octocat/hello-world",
		TempBranch:       "probe-branch",
		CheckPullRequest: true,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res == nil || res.Status != http.StatusCreated {
		t.Fatalf("expected HTTP 201, got %v", res)
	}
	if got.CanRead != scm.PermissionYes || got.CanPush != scm.PermissionYes || got.CanOpenPR != scm.PermissionYes {
		t.Fatalf("unexpected permissions: %+v", got)
	}
	if got.DefaultBranch != "main" || !got.BaseBranchFound || got.DeleteErr != nil {
		t.Fatalf("unexpected metadata: %+v", got)
	}
}

func TestValidateCredentialsPushOnlyNoPRPermission(t *testing.T) {
	defer gock.Off()

	gock.New("https://api.github.com").
		Get("/repos/octocat/hello-world").
		Reply(200).
		Type("application/json").
		BodyString(`{"id":1,"name":"hello-world","full_name":"octocat/hello-world","default_branch":"main"}`)

	gock.New("https://api.github.com").
		Get("/repos/octocat/hello-world/branches/main").
		Reply(200).
		Type("application/json").
		BodyString(`{"name":"main","commit":{"sha":"abc123"}}`)

	gock.New("https://api.github.com").
		Get("/repos/octocat/hello-world/branches/probe-branch").
		Reply(404).
		Type("application/json").
		BodyString(`{"message":"Branch not found"}`)

	gock.New("https://api.github.com").
		Post("/repos/octocat/hello-world/git/refs").
		Reply(201).
		Type("application/json").
		BodyString(`{"ref":"refs/heads/probe-branch","object":{"sha":"abc123"}}`)

	gock.New("https://api.github.com").
		Delete("/repos/octocat/hello-world/git/refs/heads/probe-branch").
		Reply(204)

	gock.New("https://api.github.com").
		Post("/repos/octocat/hello-world/pulls").
		Reply(403).
		Type("application/json").
		BodyString(`{"message":"Resource not accessible by personal access token"}`)

	client := NewDefault()
	got, _, err := client.Repositories.(scm.CredentialValidator).ValidateCredentials(context.Background(), &scm.ValidateCredentialsInput{
		Repo:             "octocat/hello-world",
		TempBranch:       "probe-branch",
		CheckPullRequest: true,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.CanRead != scm.PermissionYes || got.CanPush != scm.PermissionYes || got.CanOpenPR != scm.PermissionNo {
		t.Fatalf("unexpected permissions: %+v", got)
	}
}

func TestValidateCredentialsOutsideScopePushForbidden(t *testing.T) {
	defer gock.Off()

	gock.New("https://api.github.com").
		Get("/repos/octocat/hello-world").
		Reply(200).
		Type("application/json").
		BodyString(`{"id":1,"name":"hello-world","full_name":"octocat/hello-world","default_branch":"main","permissions":{"push":true}}`)

	gock.New("https://api.github.com").
		Get("/repos/octocat/hello-world/branches/main").
		Reply(200).
		Type("application/json").
		BodyString(`{"name":"main","commit":{"sha":"abc123"}}`)

	gock.New("https://api.github.com").
		Post("/repos/octocat/hello-world/git/refs").
		Reply(403).
		Type("application/json").
		BodyString(`{"message":"Resource not accessible by personal access token"}`)

	client := NewDefault()
	got, _, err := client.Repositories.(scm.CredentialValidator).ValidateCredentials(context.Background(), &scm.ValidateCredentialsInput{
		Repo:             "octocat/hello-world",
		CheckPullRequest: true,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.CanRead != scm.PermissionYes || got.CanPush != scm.PermissionNo || got.CanOpenPR != scm.PermissionUnknown {
		t.Fatalf("unexpected permissions: %+v", got)
	}
}

func TestValidateCredentialsDirectPushSkipsPRProbe(t *testing.T) {
	defer gock.Off()

	gock.New("https://api.github.com").
		Get("/repos/octocat/hello-world").
		Reply(200).
		Type("application/json").
		BodyString(`{"id":1,"name":"hello-world","full_name":"octocat/hello-world","default_branch":"main"}`)

	gock.New("https://api.github.com").
		Get("/repos/octocat/hello-world/branches/main").
		Reply(200).
		Type("application/json").
		BodyString(`{"name":"main","commit":{"sha":"abc123"}}`)

	gock.New("https://api.github.com").
		Get("/repos/octocat/hello-world/branches/probe-branch").
		Reply(404).
		Type("application/json").
		BodyString(`{"message":"Branch not found"}`)

	gock.New("https://api.github.com").
		Post("/repos/octocat/hello-world/git/refs").
		Reply(201).
		Type("application/json").
		BodyString(`{"ref":"refs/heads/probe-branch","object":{"sha":"abc123"}}`)

	gock.New("https://api.github.com").
		Delete("/repos/octocat/hello-world/git/refs/heads/probe-branch").
		Reply(204)

	client := NewDefault()
	got, _, err := client.Repositories.(scm.CredentialValidator).ValidateCredentials(context.Background(), &scm.ValidateCredentialsInput{
		Repo:             "octocat/hello-world",
		TempBranch:       "probe-branch",
		CheckPullRequest: false,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.CanRead != scm.PermissionYes || got.CanPush != scm.PermissionYes || got.CanOpenPR != scm.PermissionUnknown {
		t.Fatalf("unexpected permissions: %+v", got)
	}
}

func TestValidateCredentialsMissingBaseBranch(t *testing.T) {
	defer gock.Off()

	gock.New("https://api.github.com").
		Get("/repos/octocat/hello-world").
		Reply(200).
		Type("application/json").
		BodyString(`{"id":1,"name":"hello-world","full_name":"octocat/hello-world","default_branch":"main"}`)

	gock.New("https://api.github.com").
		Get("/repos/octocat/hello-world/branches/does-not-exist").
		Reply(404).
		Type("application/json").
		BodyString(`{"message":"Branch not found"}`)

	client := NewDefault()
	got, _, err := client.Repositories.(scm.CredentialValidator).ValidateCredentials(context.Background(), &scm.ValidateCredentialsInput{
		Repo:             "octocat/hello-world",
		BaseBranch:       "does-not-exist",
		CheckPullRequest: true,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.CanRead != scm.PermissionYes || got.BaseBranchFound || got.CanPush != scm.PermissionUnknown {
		t.Fatalf("unexpected result: %+v", got)
	}
}

func TestValidateCredentialsUnauthorized(t *testing.T) {
	defer gock.Off()

	gock.New("https://api.github.com").
		Get("/repos/octocat/hello-world").
		Reply(401).
		Type("application/json").
		BodyString(`{"message":"Bad credentials"}`)

	client := NewDefault()
	got, res, err := client.Repositories.(scm.CredentialValidator).ValidateCredentials(context.Background(), &scm.ValidateCredentialsInput{
		Repo:             "octocat/hello-world",
		CheckPullRequest: true,
	})
	if err == nil {
		t.Fatal("expected error for 401")
	}
	if res == nil || res.Status != http.StatusUnauthorized {
		t.Fatalf("expected HTTP 401, got %v", res)
	}
	if got.CanRead != scm.PermissionNo {
		t.Fatalf("expected CanRead=no, got %+v", got)
	}
}

func TestValidateCredentialsDeleteFailureRecorded(t *testing.T) {
	defer gock.Off()

	gock.New("https://api.github.com").
		Get("/repos/octocat/hello-world").
		Reply(200).
		Type("application/json").
		BodyString(`{"id":1,"name":"hello-world","full_name":"octocat/hello-world","default_branch":"main"}`)

	gock.New("https://api.github.com").
		Get("/repos/octocat/hello-world/branches/main").
		Reply(200).
		Type("application/json").
		BodyString(`{"name":"main","commit":{"sha":"abc123"}}`)

	gock.New("https://api.github.com").
		Get("/repos/octocat/hello-world/branches/probe-branch").
		Reply(404).
		Type("application/json").
		BodyString(`{"message":"Branch not found"}`)

	gock.New("https://api.github.com").
		Post("/repos/octocat/hello-world/git/refs").
		Reply(201).
		Type("application/json").
		BodyString(`{"ref":"refs/heads/probe-branch","object":{"sha":"abc123"}}`)

	gock.New("https://api.github.com").
		Delete("/repos/octocat/hello-world/git/refs/heads/probe-branch").
		Reply(500).
		Type("application/json").
		BodyString(`{"message":"Internal Server Error"}`)

	client := NewDefault()
	got, _, err := client.Repositories.(scm.CredentialValidator).ValidateCredentials(context.Background(), &scm.ValidateCredentialsInput{
		Repo:             "octocat/hello-world",
		TempBranch:       "probe-branch",
		CheckPullRequest: false,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.CanPush != scm.PermissionYes || got.DeleteErr == nil {
		t.Fatalf("expected CanPush=yes with DeleteErr set, got %+v", got)
	}
}
