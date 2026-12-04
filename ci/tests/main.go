package tests

import (
    "context"
    "encoding/csv"
    "encoding/json"
    "fmt"
    "strings"
    "slices"

    "dagger.io/dagger/core"
    "dagger/tests/internal/dagger"
)

type Tests struct {
    // Image the build runs on.
    BaseImageAddress string

    // +private
    Source *dagger.Directory

    // +private
    Workspace *dagger.Workspace
}

func New(
    ws *dagger.Workspace,
    // +default="alpine:3.21"
    baseImageAddress string,
) *Tests {
    return &Tests{
        BaseImageAddress: baseImageAddress,
        Workspace: ws,
        Source: ws.Directory("/", dagger.WorkspaceDirectoryOpts{
            Exclude: []string{"**/.git", "**/.dagger", "**/vendor"},
        }),
    }
}

// A container with the source mounted, ready to build on.
func (m *Tests) Container() *dagger.Container {
    return core.NewContainer().
        From(m.BaseImageAddress).
        WithDirectory("/src", m.Source).
        WithWorkdir("/src")
}

// ContainerHasDeps checks that requirements.txt installed what the pipeline imports.
func (m *Tests) ContainerHasDeps(ctx context.Context) error {
    _, err := dag.Pipeline(m.Workspace).
        Container().
        WithExec([]string{
            "python", "-c",
            "import torch, torchvision, pandas, boto3, dvc",
        }).
        Sync(ctx)
    return err
}

// LoadDataHasMetadata checks that LoadData returns a metadata CSV containing the columns required by load_image_dataset().
func (m *Tests) LoadDataHasMetadata(ctx context.Context) error {
    data := dag.Pipeline(m.Workspace).LoadData()

    contents, err := data.File("images/metadata.csv").Contents(ctx)
    if err != nil {
        return fmt.Errorf("cannot read images/metadata.csv: %w", err)
    }

    reader := csv.NewReader(strings.NewReader(contents))

    header, err := reader.Read()
    if err != nil {
        return fmt.Errorf("cannot read metadata CSV header: %w", err)
    }

    columns := make(map[string]bool)
    for _, col := range header {
        columns[col] = true
    }

    for _, col := range []string{"filename", "class"} {
        if !columns[col] {
            return fmt.Errorf("metadata.csv is missing column %q", col)
        }
    }

    return nil
}

// TrainProducesArtifacts checks that training produces the artifacts required by later pipeline stages.
func (m *Tests) TrainProducesArtifacts(ctx context.Context) error {
    out := dag.Pipeline(m.Workspace).Train()

    entries, err := out.Entries(ctx)
    if err != nil {
        return fmt.Errorf("cannot read Train output: %w", err)
    }

    if !slices.Contains(entries, "mlflow-state/") {
        return fmt.Errorf("Train output has no mlflow-state/ directory")
    }

    contents, err := out.File("artifacts/model_results.json").Contents(ctx)
    if err != nil {
        return fmt.Errorf("cannot read artifacts/model_results.json: %w", err)
    }

    if !json.Valid([]byte(contents)) {
        return fmt.Errorf("model_results.json contains invalid JSON")
    }

    return nil
}