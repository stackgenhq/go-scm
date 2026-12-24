// Copyright 2026 StackGen Inc. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package bitbucket

import (
	"context"
	"net/http"
	"testing"

	"github.com/drone/go-scm/scm"
	"github.com/h2non/gock"
)

func TestValidateCredentialsFullAccess(t *testing.T) {
	defer gock.Off()

	gock.New("https://api.bitbucket.org").
		Get("/2.0/repositories/acme/infra/refs/branches").
		Reply(200).
		JSON(map[string]any{
			"values": []map[string]any{
				{"name": "main", "target": map[string]any{"hash": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}},
			},
		})

	gock.New("https://api.bitbucket.org").
		Post("/2.0/repositories/acme/infra/refs/branches").
		Reply(201).
		JSON(map[string]any{"name": "stackgen_val"})

	gock.New("https://api.bitbucket.org").
		Delete("/2.0/repositories/acme/infra/refs/branches/stackgen_val").
		Reply(204)

	gock.New("https://api.bitbucket.org").
		Post("/2.0/repositories/acme/infra/pullrequests").
		Reply(400).
		JSON(map[string]any{"error": map[string]any{"message": "source branch not found"}})

	client := NewDefault()
	got, _, err := client.Repositories.ValidateCredentials(context.Background(), &scm.ValidateCredentialsInput{
		Repo:             "acme/infra",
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
	if !gock.IsDone() {
		t.Fatalf("expected all mocks to be called")
	}
}

func TestValidateCredentialsReadOnly(t *testing.T) {
	defer gock.Off()

	gock.New("https://api.bitbucket.org").
		Get("/2.0/repositories/acme/infra/refs/branches").
		Reply(200).
		JSON(map[string]any{
			"values": []map[string]any{
				{"name": "main", "target": map[string]any{"hash": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}},
			},
		})

	gock.New("https://api.bitbucket.org").
		Post("/2.0/repositories/acme/infra/refs/branches").
		Reply(http.StatusForbidden).
		JSON(map[string]any{"error": map[string]any{"message": "Your credentials lack one or more required privilege scopes."}})

	client := NewDefault()
	got, _, err := client.Repositories.ValidateCredentials(context.Background(), &scm.ValidateCredentialsInput{
		Repo:             "acme/infra",
		BaseBranch:       "main",
		TempBranch:       "stackgen_val",
		CheckPullRequest: true,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.CanRead != scm.PermissionYes || got.CanPush != scm.PermissionNo {
		t.Fatalf("expected read=yes push=no, got %+v", got)
	}
}

func TestValidateCredentialsPushOnlyNoPR(t *testing.T) {
	defer gock.Off()

	gock.New("https://api.bitbucket.org").
		Get("/2.0/repositories/acme/infra/refs/branches").
		Reply(200).
		JSON(map[string]any{
			"values": []map[string]any{
				{"name": "main", "target": map[string]any{"hash": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}},
			},
		})

	gock.New("https://api.bitbucket.org").
		Post("/2.0/repositories/acme/infra/refs/branches").
		Reply(201).
		JSON(map[string]any{"name": "stackgen_val"})

	gock.New("https://api.bitbucket.org").
		Delete("/2.0/repositories/acme/infra/refs/branches/stackgen_val").
		Reply(204)

	gock.New("https://api.bitbucket.org").
		Post("/2.0/repositories/acme/infra/pullrequests").
		Reply(http.StatusForbidden).
		JSON(map[string]any{"error": map[string]any{"message": "Your credentials lack one or more required privilege scopes."}})

	client := NewDefault()
	got, _, err := client.Repositories.ValidateCredentials(context.Background(), &scm.ValidateCredentialsInput{
		Repo:             "acme/infra",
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
