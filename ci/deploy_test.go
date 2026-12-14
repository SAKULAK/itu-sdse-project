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

func TestBuildDeployArgs(t *testing.T) {
	tests := []struct {
		name, owner, tag string
		want             []string
		wantErr          string
	}{
		{"commit SHA", "team", "20ac4e3", []string{"bash", "scripts/azure/deploy.sh", "team", "20ac4e3"}, ""},
		{"preserve script inputs", "My-Team", "RC-1", []string{"bash", "scripts/azure/deploy.sh", "My-Team", "RC-1"}, ""},
		{"missing owner", "", "latest", nil, "owner"},
		{"blank owner", "  ", "latest", nil, "owner"},
		{"missing tag", "team", "", nil, "tag"},
		{"blank tag", "team", "\t", nil, "tag"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := buildDeployArgs(tt.owner, tt.tag)
			checkError(t, err, tt.wantErr)
			if !slices.Equal(got, tt.want) {
				t.Errorf("buildDeployArgs() = %q, want %q", got, tt.want)
			}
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
	checkError(t, err, wantErr)
}

func checkError(t *testing.T, err error, wantErr string) {
	t.Helper()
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

func TestValidateBaseURL(t *testing.T) {
	tests := []struct {
		name, baseURL string
		wantErr       bool
	}{
		{"Azure HTTPS", "https://app.azurecontainerapps.io", false},
		{"localhost with port", "http://localhost:5001", false},
		{"Dagger service", "http://serving:5001", false},
		{"empty URL", "", true},
		{"missing scheme", "app.example", true},
		{"missing hostname", "http://:5001", true},
		{"unsupported scheme", "ftp://app.example", true},
		{"malformed hostname", "https://bad host", true},
		{"invalid port", "http://localhost:abc", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateBaseURL(tt.baseURL)
			if (err != nil) != tt.wantErr {
				t.Errorf("validateBaseURL(%q) error = %v, wantErr %v", tt.baseURL, err, tt.wantErr)
			}
		})
	}
}

func TestBuildSmokeTestArgs(t *testing.T) {
	const baseURL = "http://serving:5001"
	tests := []struct {
		name, url, tag string
		want           []string
		wantErr        bool
	}{
		{"without tag", baseURL, "", []string{"python", "-m", "bsops_the_final.serving.smoke_test", baseURL}, false},
		{"with tag", baseURL, "test-tag", []string{"python", "-m", "bsops_the_final.serving.smoke_test", baseURL, "test-tag"}, false},
		{"empty URL", "", "test-tag", nil, true},
		{"relative URL", "/health", "", nil, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := buildSmokeTestArgs(tt.url, tt.tag)
			if (err != nil) != tt.wantErr {
				t.Errorf("buildSmokeTestArgs() error = %v, wantErr %v", err, tt.wantErr)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("buildSmokeTestArgs() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestSmokeTestRejectsInvalidURLBeforeLoadingData(t *testing.T) {
	// No Dagger workspace is needed when the URL is invalid.
	p := &Pipeline{}
	got, err := p.SmokeTest(t.Context(), "", "test-tag")
	checkStringResult(t, got, err, "", "valid HTTP(S) URL")
}
