package pipeline

import (
	"slices"
	"strings"
	"testing"
)

func TestBuildImageReference(t *testing.T) {
	tests := []struct {
		name, owner, tag string
		want, wantErr    string
	}{
		{"commit SHA", "team", "20ac4e3", "ghcr.io/team/model-serve:20ac4e3", ""},
		{"lowercase owner only", "My-Team", "RC-1", "ghcr.io/my-team/model-serve:RC-1", ""},
		{"missing owner", "", "latest", "", "owner"},
		{"missing tag", "team", "", "", "tag"},
		{"blank tag", "team", "  ", "", "tag"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := buildImageReference(tt.owner, tt.tag)
			checkStringResult(t, got, err, tt.want, tt.wantErr)
		})
	}
}

func TestParseDeployOutput(t *testing.T) {
	tests := []struct {
		name, output  string
		want, wantErr string
	}{
		{
			"Azure deployment",
			`{"url":"https://app.azurecontainerapps.io","health_url":"https://app.azurecontainerapps.io/health"}`,
			"https://app.azurecontainerapps.io", "",
		},
		{"HTTP with port", `{"url":"http://localhost:5001"}`, "http://localhost:5001", ""},
		{"invalid JSON", `{"url":`, "", "parse deploy output JSON"},
		{"wrong type", `{"url":123}`, "", "parse deploy output JSON"},
		{"missing URL", `{"health_url":"https://app.example/health"}`, "", "valid HTTP(S) URL"},
		{"empty URL", `{"url":""}`, "", "valid HTTP(S) URL"},
		{"missing host", `{"url":"https://"}`, "", "valid HTTP(S) URL"},
		{"unsupported scheme", `{"url":"ftp://app.example"}`, "", "valid HTTP(S) URL"},
		{"invalid host", `{"url":"https://bad host"}`, "", "valid HTTP(S) URL"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseDeployOutput(tt.output)
			checkStringResult(t, got, err, tt.want, tt.wantErr)
		})
	}
}

func checkStringResult(t *testing.T, got string, err error, want, wantErr string) {
	t.Helper()
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if wantErr == "" {
		if err != nil {
			t.Errorf("unexpected error: %v", err)
		}
		return
	}
	if err == nil || !strings.Contains(err.Error(), wantErr) {
		t.Errorf("expected error containing %q, got %v", wantErr, err)
	}
}

func TestBuildSmokeTestArgs(t *testing.T) {
	const baseURL = "http://serving:5001"
	tests := []struct {
		name, tag string
		want      []string
	}{
		{"without tag", "", []string{"python", "-m", "bsops_the_final.serving.smoke_test", baseURL}},
		{"with tag", "test-tag", []string{"python", "-m", "bsops_the_final.serving.smoke_test", baseURL, "test-tag"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := buildSmokeTestArgs(baseURL, tt.tag); !slices.Equal(got, tt.want) {
				t.Errorf("buildSmokeTestArgs() = %q, want %q", got, tt.want)
			}
		})
	}
}
