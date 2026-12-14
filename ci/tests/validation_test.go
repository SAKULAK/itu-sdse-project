package tests

import (
	"strings"
	"testing"
)

func TestAssertCSVColumns(t *testing.T) {
	tests := []struct {
		name, contents, wantErr string
	}{
		{"valid metadata", "filename,class\nimage.jpg,1", ""},
		{"reordered with extra column", "class,id,filename\r\n0,1,image.jpg", ""},
		{"quoted header", `"filename","class"`, ""},
		{"missing class", "filename,class_name", `metadata.csv is missing column "class"`},
		{"missing filename", "id,class", `metadata.csv is missing column "filename"`},
		{"empty file", "", "cannot read metadata.csv header"},
		{"malformed header", `"filename,class`, "cannot read metadata.csv header"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := assertCSVColumns(tt.contents, "metadata.csv", []string{"filename", "class"})
			checkValidationError(t, err, tt.wantErr)
		})
	}
}

func TestValidateJSONContents(t *testing.T) {
	versionKeys := []string{"model_version", "trained_at"}
	tests := []struct {
		name, contents string
		keys           []string
		wantErr        string
	}{
		{"no required keys", `{"accuracy":0.9}`, nil, ""},
		{"version metadata", `{"model_version":"1","trained_at":"2026-12-10"}`, versionKeys, ""},
		{"fallback version", `{"model_version":"7","trained_at":null}`, versionKeys, ""},
		{"missing timestamp", `{"model_version":"1"}`, versionKeys, `artifact.json is missing key "trained_at"`},
		{"missing version", `{"trained_at":null}`, versionKeys, `artifact.json is missing key "model_version"`},
		{"malformed JSON", `{"accuracy":`, nil, "artifact.json contains invalid JSON"},
		{"array", `[]`, nil, "artifact.json contains invalid JSON"},
		{"null", `null`, nil, "artifact.json must contain a JSON object"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateJSONContents(tt.contents, "artifact.json", tt.keys...)
			checkValidationError(t, err, tt.wantErr)
		})
	}
}

func checkValidationError(t *testing.T, err error, wantErr string) {
	t.Helper()
	if wantErr == "" {
		if err != nil {
			t.Errorf("unexpected validation error: %v", err)
		}
		return
	}
	if err == nil || !strings.Contains(err.Error(), wantErr) {
		t.Errorf("expected error containing %q, got %v", wantErr, err)
	}
}
