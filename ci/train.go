package pipeline

// Training stage: pull data from DVC, train the model, and export the winning
// servable artifact (models/model + version.json + drift_baseline_stats.json).

import (
	"context"

	"dagger/pipeline/internal/dagger"

	"dagger.io/dagger/core"
)

// Load data from DVC. Assumes that the data is stored in a DVC repository and that the DVC remote is configured.
func (m *Pipeline) LoadData() *dagger.Directory {
	container := m.Container().
		WithDirectory("/src/bsops_the_final", m.Source.Directory("bsops_the_final")).
		WithDirectory("/src/data", m.DataPointers.Directory("data")).
		WithDirectory("/src/.dvc", m.Source.Directory(".dvc")).
		WithExec([]string{"dvc", "config", "--local", "core.no_scm", "true"}).
		WithExec([]string{"dvc", "pull",
			"data/images/metadata.csv.dvc",
			"data/test/metadata.csv.dvc",
			"-v"}).
		WithExec([]string{"python", "-c", `
from bsops_the_final.data.loader import pull_data_from_dvc

pull_data_from_dvc(
    "data/images/metadata.csv",
    "data/images/raw",
    "data/test/metadata.csv",
    "data/test",
)
`})

	return container.Directory("/src/data")
}

// Train runs the training script on the data pulled by LoadData.
//
// Returns everything later stages need, laid out like the project root so it can be
// mounted straight at /src:
//   - mlflow-state/  MLflow tracking db + logged models (model selection, promotion, export)
//   - artifacts/     model_results.json (deployment) and drift_baseline_stats.json (serving)
func (m *Pipeline) Train(ctx context.Context) (*dagger.Directory, error) {
	dataDir := m.LoadData()

	ctr, err := m.Container().
		WithDirectory("/src/bsops_the_final", m.Source.Directory("bsops_the_final")).
		WithDirectory("/src/data", dataDir).
		WithExec([]string{"python", "-m", "bsops_the_final.train"}).
		Sync(ctx)
	if err != nil {
		return nil, err
	}

	return ctr.Directory("/src").Filter(core.DirectoryFilterOpts{
		Include: []string{"mlflow-state/", "artifacts/"},
	}), nil
}

// Model selection, promotion and export (python -m bsops_the_final.deployment).
//
// Takes the output of Train (mlflow-state/ + artifacts/) and returns it with the
// updated model registry plus models/model, the servable model with version.json.
func (m *Pipeline) Export(
	ctx context.Context,
	// Output of Train: a directory holding mlflow-state/ and artifacts/.
	trained *dagger.Directory,
) (*dagger.Directory, error) {
	ctr, err := m.Container().
		WithDirectory("/src/bsops_the_final", m.Source.Directory("bsops_the_final")).
		WithDirectory("/src", trained).
		WithExec([]string{"python", "-m", "bsops_the_final.deployment"}).
		Sync(ctx)
	if err != nil {
		return nil, err
	}

	return ctr.Directory("/src").Filter(core.DirectoryFilterOpts{
		Include: []string{"mlflow-state/", "artifacts/", "models/"},
	}), nil
}
