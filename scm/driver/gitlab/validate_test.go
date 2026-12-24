// Copyright 2026 StackGen Inc. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package gitlab

import (
	"context"
	"net/http"
	"testing"

	"github.com/drone/go-scm/scm"
	"github.com/h2non/gock"
)

func TestValidateCredentialsFullAccess(t *testing.T) {
	defer gock.Off()

	gock.New("https://gitlab.com").
		Get("/api/v4/projects/acme/infra/repository/branches").
		Reply(200).
		JSON([]map[string]any{
			{"name": "main", "commit": map[string]any{"id": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}},
		})

	gock.New("https://gitlab.com").
		Post("/api/v4/projects/acme/infra/repository/branches").
		Reply(201).
		JSON(map[string]any{"name": "stackgen_val"})

	gock.New("https://gitlab.com").
		Delete("/api/v4/projects/acme/infra/repository/branches/stackgen_val").
		Reply(204)

	gock.New("https://gitlab.com").
		Post("/api/v4/projects/acme/infra/merge_requests").
		Reply(422).
		JSON(map[string]any{"message": "Source branch does not exist"})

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

	gock.New("https://gitlab.com").
		Get("/api/v4/projects/acme/infra/repository/branches").
		Reply(200).
		JSON([]map[string]any{
			{"name": "main", "commit": map[string]any{"id": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}},
		})

	gock.New("https://gitlab.com").
		Post("/api/v4/projects/acme/infra/repository/branches").
		Reply(http.StatusForbidden).
		JSON(map[string]any{"message": "403 Forbidden"})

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

func TestValidateCredentialsPushOnlyNoMR(t *testing.T) {
	defer gock.Off()

	gock.New("https://gitlab.com").
		Get("/api/v4/projects/acme/infra/repository/branches").
		Reply(200).
		JSON([]map[string]any{
			{"name": "main", "commit": map[string]any{"id": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}},
		})

	gock.New("https://gitlab.com").
		Post("/api/v4/projects/acme/infra/repository/branches").
		Reply(201).
		JSON(map[string]any{"name": "stackgen_val"})

	gock.New("https://gitlab.com").
		Delete("/api/v4/projects/acme/infra/repository/branches/stackgen_val").
		Reply(204)

	gock.New("https://gitlab.com").
		Post("/api/v4/projects/acme/infra/merge_requests").
		Reply(http.StatusForbidden).
		JSON(map[string]any{"message": "403 Forbidden"})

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
