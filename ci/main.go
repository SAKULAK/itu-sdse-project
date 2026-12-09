package pipeline

import (
	"context"
	"dagger/pipeline/internal/dagger"
	"encoding/json"
	"fmt"

	"dagger.io/dagger/core"
)

type Pipeline struct {
	// Image the build runs on.
	BaseImageAddress string

	// +private
	Source *dagger.Directory

	// The DVC pointer files (data/**/*.dvc). Loaded separately because .gitignore
	// ignores /data/, so Source never contains them.
	// +private
	DataPointers *dagger.Directory
}

type ReleaseResult struct {
	// The image reference of the published serving image.
	ImageRef string

	// The URL of the deployed Azure Web App, if deploy=true.
	DeployedUrl string

	ModelDirectory *dagger.Directory
}

// Constructor for a new Pipeline. Defines the base image and source directory.
func New(
	ws *dagger.Workspace,
	// +default="ghcr.io/astral-sh/uv:python3.13-trixie-slim"
	baseImageAddress string,
) *Pipeline {
	return &Pipeline{
		BaseImageAddress: baseImageAddress,
		Source: ws.Directory("/", dagger.WorkspaceDirectoryOpts{
			Gitignore: true,
			Include:   []string{"bsops_the_final/", "tests/", "requirements*.txt", "data/", ".dvc/", "scripts/", "infra/"},
			// .dvc/cache is NOT excluded: there is no DVC remote, the metadata CSVs live in the
			// cache committed to git, and `dvc pull` restores them from there.
			Exclude: []string{"**/__pycache__", "**/.pytest_cache", ".dvc/tmp", ".dvc/config.local"},
		}),
		DataPointers: ws.Directory("/", dagger.WorkspaceDirectoryOpts{
			Include: []string{"data/**/*.dvc"},
		}),
	}
}

// Base container for the pipeline. Installs dependencies from requirements.txt and sets the working directory to /src.
func (m *Pipeline) Container() *dagger.Container {
	return core.NewContainer().
		From(m.BaseImageAddress).
		WithDirectory("/src", m.Source, core.ContainerWithDirectoryOpts{
			Include: []string{"requirements*.txt"},
		}).
		WithWorkdir("/src").
		WithExec([]string{"uv", "pip", "install", "--system", "--no-cache", "-r", "requirements.txt"})
}

func (m *Pipeline) Release(
	ctx context.Context,
	owner string,
	tag string,
	token *dagger.Secret,
	clientId *dagger.Secret,
	clientSecret *dagger.Secret,
	tenantId *dagger.Secret,
	subscriptionId *dagger.Secret,
	// +default=true
	deploy bool,
	// +default="mcr.microsoft.com/azure-cli:latest"
	azureCliImage string,
	// +default="norwayeast"
	location string,
) (ReleaseResult, error) {
	trained, err := m.Train(ctx)
	if err != nil {
		return ReleaseResult{}, err
	}
	exported, err := m.Export(ctx, trained)
	if err != nil {
		return ReleaseResult{}, err
	}
	ref, err := m.Publish(ctx, exported, owner, tag, token, "")
	if err != nil || !deploy {
		return ReleaseResult{ModelDirectory: exported, ImageRef: ref, DeployedUrl: ""}, err
	}
	deployOut, err := m.Deploy(ctx, owner, tag, clientId, clientSecret, tenantId, subscriptionId,
		azureCliImage, location)
	if err != nil {
		return ReleaseResult{ModelDirectory: exported, ImageRef: ref, DeployedUrl: ""}, err
	}

	var deployInfo struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal([]byte(deployOut), &deployInfo); err != nil {
		return ReleaseResult{ModelDirectory: exported, ImageRef: ref, DeployedUrl: ""}, fmt.Errorf("parse deploy output JSON: %w (output: %q)", err, deployOut)
	}

	if _, err := m.SmokeTest(ctx, deployInfo.URL, tag); err != nil {
		return ReleaseResult{ModelDirectory: exported, ImageRef: ref, DeployedUrl: deployInfo.URL}, err
	}

	return ReleaseResult{ModelDirectory: exported, ImageRef: ref, DeployedUrl: deployInfo.URL}, nil
}
