// Copyright 2017 Drone.IO Inc. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package azure

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/drone/go-scm/scm"

	"github.com/google/go-cmp/cmp"
	"github.com/h2non/gock"
)

func TestPullCreate(t *testing.T) {
	defer gock.Off()

	gock.New("https:/dev.azure.com/").
		Post("/ORG/PROJ/_apis/git/repositories/REPOID/").
		Reply(201).
		Type("application/json").
		File("testdata/pr.json")

	input := scm.PullRequestInput{
		Title:  "test_pr",
		Body:   "test_pr_body",
		Source: "pr_branch",
		Target: "main",
	}

	client := NewDefault("ORG", "PROJ")
	got, _, err := client.PullRequests.Create(context.Background(), "REPOID", &input)
	if err != nil {
		t.Error(err)
		return
	}

	want := new(scm.PullRequest)
	raw, _ := os.ReadFile("testdata/pr.json.golden")
	_ = json.Unmarshal(raw, want)

	if diff := cmp.Diff(got, want); diff != "" {
		t.Errorf("Unexpected Results")
		t.Log(diff)
	}
}

func TestPullFind(t *testing.T) {
	defer gock.Off()

	gock.New("https:/dev.azure.com/").
		Get("/ORG/PROJ/_apis/git/repositories/REPOID/pullrequests/1").
		Reply(200).
		Type("application/json").
		File("testdata/pr.json")

	client := NewDefault("ORG", "PROJ")
	got, _, err := client.PullRequests.Find(context.Background(), "REPOID", 1)
	if err != nil {
		t.Error(err)
		return
	}

	want := new(scm.PullRequest)
	raw, _ := os.ReadFile("testdata/pr.json.golden")
	_ = json.Unmarshal(raw, want)

	if diff := cmp.Diff(got, want); diff != "" {
		t.Errorf("Unexpected Results")
		t.Log(diff)
	}
}

func TestPullListCommits(t *testing.T) {
	defer gock.Off()

	gock.New("https:/dev.azure.com/").
		Get("/ORG/PROJ/_apis/git/repositories/REPOID/pullRequests/1/commits").
		Reply(200).
		Type("application/json").
		File("testdata/commits.json")

	client := NewDefault("ORG", "PROJ")
	got, _, err := client.PullRequests.ListCommits(context.Background(), "REPOID", 1, scm.ListOptions{})
	if err != nil {
		t.Error(err)
		return
	}

	want := []*scm.Commit{}
	raw, _ := os.ReadFile("testdata/commits.json.golden")
	_ = json.Unmarshal(raw, &want)

	if diff := cmp.Diff(got, want); diff != "" {
		t.Errorf("Unexpected Results")
		t.Log(diff)
	}
}

func TestPullClose(t *testing.T) {
	defer gock.Off()

	gock.New("https:/dev.azure.com/").
		Patch("/ORG/PROJ/_apis/git/repositories/REPOID/pullrequests/1").
		MatchParam("api-version", "6.0").
		Reply(200).
		Type("application/json")

	client := NewDefault("ORG", "PROJ")
	_, err := client.PullRequests.Close(context.Background(), "REPOID", 1)
	if err != nil {
		t.Error(err)
	}
}

func TestPullList(t *testing.T) {
	tests := []struct {
		name     string
		opts     scm.PullRequestListOptions
		status   string
		top      string
		skip     string
		fixture  string
		golden   string
		nextPage int
	}{
		{
			name:    "open",
			opts:    scm.PullRequestListOptions{Open: true, Size: 30},
			status:  "active",
			top:     "30",
			fixture: "testdata/prs_open.json",
			golden:  "testdata/prs_open.json.golden",
		},
		{
			name:    "neither flag lists open",
			status:  "active",
			top:     "100",
			fixture: "testdata/prs_open.json",
			golden:  "testdata/prs_open.json.golden",
		},
		{
			name:    "open and closed",
			opts:    scm.PullRequestListOptions{Open: true, Closed: true, Page: 1, Size: 30},
			status:  "all",
			top:     "30",
			fixture: "testdata/prs.json",
			golden:  "testdata/prs.json.golden",
		},
		{
			name:    "closed drops active pull requests",
			opts:    scm.PullRequestListOptions{Closed: true, Size: 30},
			status:  "all",
			top:     "30",
			fixture: "testdata/prs.json",
			golden:  "testdata/prs_closed.json.golden",
		},
		{
			name:     "full page has a next page",
			opts:     scm.PullRequestListOptions{Open: true, Closed: true, Page: 3, Size: 3},
			status:   "all",
			top:      "3",
			skip:     "6",
			fixture:  "testdata/prs.json",
			golden:   "testdata/prs.json.golden",
			nextPage: 4,
		},
		{
			name:     "next page counts the pull requests closed drops",
			opts:     scm.PullRequestListOptions{Closed: true, Size: 3},
			status:   "all",
			top:      "3",
			fixture:  "testdata/prs.json",
			golden:   "testdata/prs_closed.json.golden",
			nextPage: 2,
		},
		{
			name:    "page without a size",
			opts:    scm.PullRequestListOptions{Open: true, Page: 2},
			status:  "active",
			top:     "100",
			skip:    "100",
			fixture: "testdata/prs_open.json",
			golden:  "testdata/prs_open.json.golden",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			defer gock.Off()

			gock.New("https:/dev.azure.com/").
				Get("/ORG/PROJ/_apis/git/repositories/REPOID/pullrequests").
				Reply(200).
				Type("application/json").
				File(test.fixture)

			client := NewDefault("ORG", "PROJ")
			sent := recordRequest(client)
			got, res, err := client.PullRequests.List(context.Background(), "REPOID", test.opts)
			if err != nil {
				t.Fatal(err)
			}

			wantQuery := map[string]string{
				"api-version":           "6.0",
				"searchCriteria.status": test.status,
				"$top":                  test.top,
				"$skip":                 test.skip,
			}
			for key, value := range wantQuery {
				if got := sent.query.Get(key); got != value {
					t.Errorf("Want query %s %q, got %q", key, value, got)
				}
			}

			want := []*scm.PullRequest{}
			raw, _ := os.ReadFile(test.golden)
			_ = json.Unmarshal(raw, &want)

			if diff := cmp.Diff(got, want); diff != "" {
				t.Errorf("Unexpected Results")
				t.Log(diff)
			}
			if got, want := res.Page.Next, test.nextPage; got != want {
				t.Errorf("Want next page %d, got %d", want, got)
			}
		})
	}
}

func TestPullListEmpty(t *testing.T) {
	defer gock.Off()

	gock.New("https:/dev.azure.com/").
		Get("/ORG/PROJ/_apis/git/repositories/REPOID/pullrequests").
		Reply(200).
		Type("application/json").
		BodyString(`{"value":[],"count":0}`)

	client := NewDefault("ORG", "PROJ")
	got, _, err := client.PullRequests.List(context.Background(), "REPOID", scm.PullRequestListOptions{Open: true})
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || len(got) != 0 {
		t.Errorf("Want an empty list, got %v", got)
	}
}

func TestPullListError(t *testing.T) {
	defer gock.Off()

	gock.New("https:/dev.azure.com/").
		Get("/ORG/PROJ/_apis/git/repositories/REPOID/pullrequests").
		Reply(404).
		Type("application/json").
		File("testdata/pr_error.json")

	client := NewDefault("ORG", "PROJ")
	got, res, err := client.PullRequests.List(context.Background(), "REPOID", scm.PullRequestListOptions{Open: true})
	expectPullError(t, res, err)
	if got != nil {
		t.Errorf("Want no pull requests, got %v", got)
	}
}

func TestPullUpdate(t *testing.T) {
	tests := []struct {
		name  string
		input scm.PullRequestInput
		body  string
	}{
		{
			name:  "all fields",
			input: scm.PullRequestInput{Title: "test_pr", Body: "test_pr_body", Target: "main"},
			body:  `{"title":"test_pr","description":"test_pr_body","targetRefName":"refs/heads/main"}`,
		},
		{
			name:  "title only",
			input: scm.PullRequestInput{Title: "test_pr"},
			body:  `{"title":"test_pr"}`,
		},
		{
			name:  "target only",
			input: scm.PullRequestInput{Target: "refs/heads/main"},
			body:  `{"targetRefName":"refs/heads/main"}`,
		},
		{
			name:  "source is not sent",
			input: scm.PullRequestInput{Title: "test_pr", Source: "other"},
			body:  `{"title":"test_pr"}`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			defer gock.Off()

			gock.New("https:/dev.azure.com/").
				Patch("/ORG/PROJ/_apis/git/repositories/REPOID/pullrequests/19").
				MatchParam("api-version", "6.0").
				Reply(200).
				Type("application/json").
				File("testdata/pr.json")

			client := NewDefault("ORG", "PROJ")
			sent := recordRequest(client)
			got, _, err := client.PullRequests.Update(context.Background(), "REPOID", 19, &test.input)
			if err != nil {
				t.Fatal(err)
			}
			if sent.body != test.body {
				t.Errorf("Want request body %s, got %s", test.body, sent.body)
			}

			want := new(scm.PullRequest)
			raw, _ := os.ReadFile("testdata/pr.json.golden")
			_ = json.Unmarshal(raw, want)

			if diff := cmp.Diff(got, want); diff != "" {
				t.Errorf("Unexpected Results")
				t.Log(diff)
			}
		})
	}
}

func TestPullUpdateError(t *testing.T) {
	defer gock.Off()

	gock.New("https:/dev.azure.com/").
		Patch("/ORG/PROJ/_apis/git/repositories/REPOID/pullrequests/19").
		Reply(404).
		Type("application/json").
		File("testdata/pr_error.json")

	client := NewDefault("ORG", "PROJ")
	got, res, err := client.PullRequests.Update(context.Background(), "REPOID", 19, &scm.PullRequestInput{Title: "test_pr"})
	expectPullError(t, res, err)
	if got != nil {
		t.Errorf("Want no pull request, got %v", got)
	}
}

func TestPullProjectRequired(t *testing.T) {
	client := NewDefault("ORG", "")
	want := ProjectRequiredError().Error()

	_, _, err := client.PullRequests.List(context.Background(), "REPOID", scm.PullRequestListOptions{})
	if err == nil || err.Error() != want {
		t.Errorf("List: want error %q, got %v", want, err)
	}
	_, _, err = client.PullRequests.Update(context.Background(), "REPOID", 19, &scm.PullRequestInput{Title: "test_pr"})
	if err == nil || err.Error() != want {
		t.Errorf("Update: want error %q, got %v", want, err)
	}
}

// expectPullError checks that the API's status and message reach the caller.
func expectPullError(t *testing.T, res *scm.Response, err error) {
	t.Helper()
	if err == nil || err.Error() != "TF401180: The requested pull request was not found." {
		t.Errorf("Want the API error message, got %v", err)
	}
	if res == nil || res.Status != 404 {
		t.Errorf("Want the 404 response, got %v", res)
	}
}

// recordedRequest is the query and body of the last request a client sent.
type recordedRequest struct {
	query url.Values
	body  string
}

func (r *recordedRequest) RoundTrip(req *http.Request) (*http.Response, error) {
	r.query = req.URL.Query()
	if req.Body != nil {
		body, err := io.ReadAll(req.Body)
		if err != nil {
			return nil, err
		}
		r.body = strings.TrimSpace(string(body))
		req.Body = io.NopCloser(strings.NewReader(string(body)))
	}
	return http.DefaultTransport.RoundTrip(req)
}

// recordRequest makes client record what it sends. gock's AddMatcher is not used
// for this because it adds the matcher to every mock in the package.
func recordRequest(client *scm.Client) *recordedRequest {
	sent := new(recordedRequest)
	client.Client = &http.Client{Transport: sent}
	return sent
}
