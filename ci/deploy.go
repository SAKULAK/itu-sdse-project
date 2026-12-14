package pipeline

// Deployment stage: bake the exported model into the serving image,
// push the image to GHCR, roll it out on Azure Container Apps, and smoke test it.
//
// The Python logic lives in bsops_the_final (serving/); the Azure CLI
// steps live in scripts/azure/. These functions only wire them into containers.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"

	"dagger/pipeline/internal/dagger"

	"dagger.io/dagger/core"
)

// The model-serving image (replaces a Dockerfile): the package, the exported model and
// the drift baseline. Serves on port 5001 via python -m bsops_the_final.serving.
//
// Try it locally: dagger call serving-image --exported=<dir> as-service up --ports 5001:5001
func (m *Pipeline) ServingImage(
	// Output of Export: a directory holding models/model and artifacts/drift_baseline_stats.json.
	exported *dagger.Directory,
) *dagger.Container {
	return m.Container().
		WithDirectory("/src/bsops_the_final", m.Source.Directory("bsops_the_final")).
		WithDirectory("/src/models/model", exported.Directory("models/model")).
		WithFile("/src/artifacts/drift_baseline_stats.json", exported.File("artifacts/drift_baseline_stats.json")).
		WithExposedPort(5001).
		WithoutEntrypoint().
		WithDefaultArgs([]string{"python", "-m", "bsops_the_final.serving"})
}

func validateImageInputs(owner, tag string) error {
	if strings.TrimSpace(owner) == "" {
		return fmt.Errorf("image owner is required")
	}
	if strings.TrimSpace(tag) == "" {
		return fmt.Errorf("image tag is required")
	}
	return nil
}

func buildImageReference(owner, tag string) (string, error) {
	if err := validateImageInputs(owner, tag); err != nil {
		return "", err
	}
	return fmt.Sprintf("ghcr.io/%s/model-serve:%s", strings.ToLower(owner), tag), nil
}

// Push the serving image to ghcr.io/<owner>/model-serve:<tag>. Returns the pushed image reference.
//
// +cache="never"
func (m *Pipeline) Publish(
	ctx context.Context,
	// Output of Export (see ServingImage).
	exported *dagger.Directory,
	// GitHub user or org that owns the package (lowercased automatically).
	owner string,
	// Image tag, e.g. the commit SHA.
	tag string,
	// Token with write:packages (GITHUB_TOKEN in Actions), e.g. env://GITHUB_TOKEN.
	token *dagger.Secret,
	// Registry username. Defaults to owner; in Actions pass github.actor.
	// +optional
	username string,
) (string, error) {
	ref, err := buildImageReference(owner, tag)
	if err != nil {
		return "", err
	}
	if username == "" {
		username = strings.ToLower(owner)
	}
	return m.ServingImage(exported).
		WithEnvVariable("IMAGE_TAG", tag).
		WithRegistryAuth("ghcr.io", username, token).
		Publish(ctx, ref)
}

func buildDeployArgs(owner, tag string) ([]string, error) {
	if err := validateImageInputs(owner, tag); err != nil {
		return nil, err
	}
	return []string{"bash", "scripts/azure/deploy.sh", owner, tag}, nil
}

// Deploy ghcr.io/<owner>/model-serve:<tag> to Azure Container Apps with scripts/azure/deploy.sh.
//
// The service principal credentials are passed as secrets, e.g. env://AZURE_CLIENT_SECRET,
// so they never end up in logs or caches. Returns the deploy script's output (ends with the URL).
//
// +cache="never"
func (m *Pipeline) Deploy(
	ctx context.Context,
	// GitHub user or org that owns the image (lowercased automatically).
	owner string,
	// Image tag to deploy (must already be published and public).
	tag string,
	clientId *dagger.Secret,
	clientSecret *dagger.Secret,
	tenantId *dagger.Secret,
	subscriptionId *dagger.Secret,
	// +default="mcr.microsoft.com/azure-cli:latest"
	azureCliImage string,
	// Azure region for the Container Apps environment. Must be one your subscription's
	// policy allows (Azure for Students only permits a few regions).
	// +default="norwayeast"
	location string,
) (string, error) {
	args, err := buildDeployArgs(owner, tag)
	if err != nil {
		return "", err
	}
	return core.NewContainer().
		From(azureCliImage).
		WithDirectory("/src/scripts/azure", m.Source.Directory("scripts/azure")).
		WithDirectory("/src/infra/azure", m.Source.Directory("infra/azure")).
		WithWorkdir("/src").
		WithSecretVariable("AZURE_CLIENT_ID", clientId).
		WithSecretVariable("AZURE_CLIENT_SECRET", clientSecret).
		WithSecretVariable("AZURE_TENANT_ID", tenantId).
		WithSecretVariable("AZURE_SUBSCRIPTION_ID", subscriptionId).
		WithEnvVariable("AZ_LOC", location).
		// Deploying has side effects: never reuse a cached run of this exec.
		WithEnvVariable("CACHE_BUSTER", time.Now().UTC().Format(time.RFC3339Nano)).
		WithExec(args).
		Stdout(ctx)
}

func parseDeployOutput(output string) (string, error) {
	var info struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal([]byte(output), &info); err != nil {
		return "", fmt.Errorf("parse deploy output JSON: %w", err)
	}
	if err := validateBaseURL(info.URL); err != nil {
		return "", fmt.Errorf("deploy output: %w", err)
	}
	return info.URL, nil
}

func validateBaseURL(baseURL string) error {
	u, err := url.Parse(baseURL)
	if err != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return fmt.Errorf("expected a valid HTTP(S) URL with a hostname")
	}
	return nil
}

func buildSmokeTestArgs(baseURL, expectedTag string) ([]string, error) {
	if err := validateBaseURL(baseURL); err != nil {
		return nil, fmt.Errorf("smoke test: %w", err)
	}
	args := []string{"python", "-m", "bsops_the_final.serving.smoke_test", baseURL}
	if expectedTag != "" {
		args = append(args, expectedTag)
	}
	return args, nil
}

// SmokeTest runs bsops_the_final.serving.smoke_test against a running serving endpoint.
//
// +cache="never"
func (m *Pipeline) SmokeTest(
	ctx context.Context,
	// Base URL of the running serving API, e.g. https://mlops-itu-jtk....azurecontainerapps.io
	url string,
	// Expected IMAGE_TAG reported by /version (e.g. the commit SHA).
	// +optional
	expectedTag string,
) (string, error) {
	args, err := buildSmokeTestArgs(url, expectedTag)
	if err != nil {
		return "", err
	}
	dataDir := m.LoadData()

	return m.Container().
		WithDirectory("/src/bsops_the_final", m.Source.Directory("bsops_the_final")).
		WithDirectory("/src/data", dataDir).
		WithEnvVariable("CACHE_BUSTER", time.Now().UTC().Format(time.RFC3339Nano)).
		WithExec(args).
		Stdout(ctx)
}
