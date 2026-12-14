package tests

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"dagger/tests/internal/dagger"

	"golang.org/x/sync/errgroup"
)

type Tests struct {
	// +private
	Source *dagger.Directory

	// +private
	Workspace *dagger.Workspace
}

func New(ws *dagger.Workspace) *Tests {
	return &Tests{
		Workspace: ws,
		Source: ws.Directory("/", dagger.WorkspaceDirectoryOpts{
			Gitignore: true,
			Include:   []string{"bsops_the_final/", "tests/", "scripts/", "infra/"},
			Exclude:   []string{"**/__pycache__", "**/.pytest_cache"},
		}),
	}
}

func assertCSVColumns(contents, path string, required []string) error {
	header, err := csv.NewReader(strings.NewReader(contents)).Read()
	if err != nil {
		return fmt.Errorf("cannot read %s header: %w", path, err)
	}
	cols := make(map[string]bool, len(header))
	for _, col := range header {
		cols[col] = true
	}
	for _, req := range required {
		if !cols[req] {
			return fmt.Errorf("%s is missing column %q", path, req)
		}
	}
	return nil
}

func assertJSONFile(ctx context.Context, dir *dagger.Directory, path string, requiredKeys ...string) error {
	contents, err := dir.File(path).Contents(ctx)
	if err != nil {
		return fmt.Errorf("cannot read %s: %w", path, err)
	}
	return validateJSONContents(contents, path, requiredKeys...)
}

func validateJSONContents(contents, path string, requiredKeys ...string) error {
	var obj map[string]any
	if err := json.Unmarshal([]byte(contents), &obj); err != nil {
		return fmt.Errorf("%s contains invalid JSON: %w", path, err)
	}
	if obj == nil {
		return fmt.Errorf("%s must contain a JSON object", path)
	}
	for _, k := range requiredKeys {
		if _, ok := obj[k]; !ok {
			return fmt.Errorf("%s is missing key %q", path, k)
		}
	}
	return nil
}

// TestContainerDeps checks that requirements.txt installs what training and serving import.
func (m *Tests) TestContainerDeps(ctx context.Context) error {
	_, err := dag.Pipeline(m.Workspace).
		Container().
		WithExec([]string{
			"python", "-c",
			"import torch, torchvision, pandas, boto3, dvc, mlflow, fastapi, uvicorn, scipy, PIL, requests",
		}).
		Sync(ctx)
	return err
}

// TestLoadData checks that LoadData returns the metadata CSVs and image directories.
func (m *Tests) TestLoadData(ctx context.Context) error {
	data := dag.Pipeline(m.Workspace).LoadData()

	for _, csvPath := range []string{"images/metadata.csv", "test/metadata.csv"} {
		contents, err := data.File(csvPath).Contents(ctx)
		if err != nil {
			return fmt.Errorf("cannot read %s: %w", csvPath, err)
		}
		if err := assertCSVColumns(contents, csvPath, []string{"filename", "class"}); err != nil {
			return err
		}
	}

	if _, err := data.Directory("images/raw").Entries(ctx); err != nil {
		return fmt.Errorf("LoadData output missing images/raw/: %w", err)
	}
	return nil
}

// TestTrain checks that training produces mlflow-state/ and the required JSON artifacts.
func (m *Tests) TestTrain(ctx context.Context) error {
	out := dag.Pipeline(m.Workspace).Train()

	entries, err := out.Entries(ctx)
	if err != nil {
		return fmt.Errorf("cannot read Train output: %w", err)
	}
	if !slices.Contains(entries, "mlflow-state/") {
		return fmt.Errorf("Train output has no mlflow-state/ directory")
	}

	if err := assertJSONFile(ctx, out, "artifacts/model_results.json"); err != nil {
		return err
	}
	return assertJSONFile(ctx, out, "artifacts/drift_baseline_stats.json")
}

// TestExport checks that Export produces a servable model with version.json and baseline stats.
func (m *Tests) TestExport(ctx context.Context) error {
	p := dag.Pipeline(m.Workspace)
	out := p.Export(p.Train())

	entries, err := out.Entries(ctx)
	if err != nil {
		return fmt.Errorf("cannot read Export output: %w", err)
	}
	if !slices.Contains(entries, "models/") {
		return fmt.Errorf("Export output has no models/ directory")
	}

	if err := assertJSONFile(ctx, out, "models/model/version.json", "model_version", "trained_at"); err != nil {
		return err
	}
	return assertJSONFile(ctx, out, "artifacts/drift_baseline_stats.json")
}

// TestServingImage starts ServingImage as a Dagger service and runs smoke_test.py against it.
func (m *Tests) TestServingImage(ctx context.Context) error {
	p := dag.Pipeline(m.Workspace)
	exported := p.Export(p.Train())

	svc := p.ServingImage(exported).
		WithEnvVariable("IMAGE_TAG", "test-tag").
		AsService()

	_, err := p.Container().
		WithDirectory("/src/bsops_the_final", m.Source.Directory("bsops_the_final")).
		WithDirectory("/src/data", p.LoadData()).
		WithServiceBinding("serving", svc).
		WithExec([]string{
			"python", "-m", "bsops_the_final.serving.smoke_test",
			"http://serving:5001", "test-tag",
		}).
		Sync(ctx)
	return err
}

// TestAll runs all pipeline tests concurrently.
func (m *Tests) TestAll(ctx context.Context) error {
	g, ctx := errgroup.WithContext(ctx)
	g.Go(func() error { return m.TestContainerDeps(ctx) })
	g.Go(func() error { return m.TestLoadData(ctx) })
	g.Go(func() error { return m.TestTrain(ctx) })
	g.Go(func() error { return m.TestExport(ctx) })
	g.Go(func() error { return m.TestServingImage(ctx) })
	return g.Wait()
}
