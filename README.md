# BSOps: The Final

ITU BDS MLOPS'26 – Exam Project

An end-to-end MLOps pipeline that trains a CNN to classify images of pharmaceutical vials, tracks experiments with MLflow, and serves the winning model as a containerised HTTP service on Azure. The original notebooks were decomposed into a Python module, and then ran by a [Dagger](https://dagger.io) pipeline written in Go and driven by GitHub Actions.

![Project architecture](./docs/project-architecture.png)

## How it works

```
 DVC data ─► Train ─► Select / Promote ─► Export ─► Publish image ─► Deploy ─► Smoke test
 (LoadData)  (train)   (deployment/)      (models/)    (GHCR)        (Azure)   (/health, /invocations)
```

1. **LoadData** – `dvc pull` restores the metadata CSVs, and `bsops_the_final.data.loader` downloads the images they reference.
2. **Train** – `python -m bsops_the_final.train` trains a baseline and CNN candidates, logging runs and models to MLflow and computing drift-baseline statistics.
3. **Export** – `python -m bsops_the_final.deployment` selects the best model, promotes it in the MLflow registry and exports a servable `models/model`.
4. **Publish** – the serving image is built by Dagger and pushed to `ghcr.io/<owner>/model-serve:<tag>`.
5. **Deploy** – the image is rolled out to Azure Container Apps (`scripts/azure/`, `infra/azure/app.yaml`).
6. **Smoke test** – the deployed endpoint is checked before the release counts as successful.

Each stage is a function in the Dagger `Pipeline` module (`ci/`), so they run the same locally and in CI.

## Project structure

The layout follows the [Cookiecutter Data Science](https://cookiecutter-data-science.drivendata.org/) convention, extended with `ci/`, `infra/`, `scripts/` and `.github/` for automation and deployment.

```
├── .github/workflows/
│   ├── test.yml            <- PR workflow: runs the Dagger test suite
│   └── ci.yml              <- main workflow: train → publish → deploy → upload artifact → validate
│
├── bsops_the_final/        <- Python source package
│   ├── cfg.py              <- Central configuration (paths, hyperparameters, ports)
│   ├── tracking.py         <- MLflow tracking setup
│   ├── train.py            <- Training entry point (python -m bsops_the_final.train)
│   ├── utils.py            <- Shared helpers
│   ├── data/
│   │   ├── dataset.py      <- Dataset class and train/val/test splitting
│   │   ├── features.py     <- Image transforms / feature preparation
│   │   └── loader.py       <- Pulls DVC-tracked metadata and downloads images
│   ├── model/
│   │   ├── CNN.py          <- CNN architecture
│   │   ├── training/       <- baseline.py, train.py, evaluate.py (training + evaluation logic)
│   │   └── inference/      <- wrapper.py: MLflow pyfunc wrapper used at inference time
│   ├── deployment/         <- Model selection, promotion and export (python -m bsops_the_final.deployment)
│   │   ├── selection.py    <- Pick the best run
│   │   ├── promote.py      <- Promote in the MLflow model registry
│   │   ├── export.py       <- Export the servable model + version.json
│   │   └── pipeline.py     <- Wires the steps together
│   └── serving/            <- Runtime service (python -m bsops_the_final.serving)
│       ├── app.py          <- FastAPI app: /health, /invocations, /drift, /version
│       ├── scoring_server.py <- Starts the MLflow scoring server
│       ├── drift.py        <- Drift detection against the training baseline
│       └── smoke_test.py   <- Post-deploy checks
│
├── ci/                     <- Dagger pipeline (Go)
│   ├── main.go             <- Pipeline module, base container, Release (end-to-end)
│   ├── train.go            <- LoadData, Train, Export stages
│   ├── deploy.go           <- ServingImage, Publish, Deploy, SmokeTest stages
│   ├── deploy_test.go      <- Go unit tests for publishing, deployment and smoke-test arguments
│   └── tests/              <- Go validation tests and Dagger integration suite
│
├── tests/                  <- Python unit tests (data, utils, selection, promote, export, pipeline)
├── data/                   <- DVC-tracked data (pointer files only; contents are not in git)
│   ├── images/             <- Training metadata (metadata.csv.dvc)
│   └── test/               <- Test metadata (metadata.csv.dvc)
├── .dvc/                   <- DVC configuration and cache
├── models/                 <- Exported/serialised models (generated)
├── notebooks/              <- Original notebooks the module was decomposed from
├── infra/
│   └─── azure/app.yaml      <- Azure Container Apps spec (deployment target)
├── scripts/azure/          <- bootstrap-sp.sh, login.sh, deploy.sh
├── docs/                   <- Architecture diagrams, dataset description, mkdocs project
├── references/, reports/   <- CCDS placeholders for reference material and generated reports
│
├── az_setup.md             <- Step-by-step Azure hosting guide
├── dagger.toml, dagger.lock <- Dagger workspace configuration
├── Makefile                <- Convenience commands (requirements, lint, format, test)
├── pyproject.toml          <- Package metadata and ruff configuration
└── requirements.txt        <- Python dependencies
```

## Getting started

### Prerequisites

- [Dagger CLI](https://docs.dagger.io/install) (the CI uses `v1.0.0-beta.25`) and Docker
- Go 1.27 for the Go tests

## Running the Go tests

Run both modules from the repository root. The table-driven unit tests check image references, Azure deployment output, smoke-test arguments, CSV headers and JSON artifacts. They include success and error cases and run without Docker or Dagger.

```bash
go -C ci test -short -v -count=1 .
go -C ci/tests test -short -v -count=1 .
```

The PR workflow runs these tests first, then runs the integration test separately. The integration test requires Docker, Dagger and network access. It downloads data, trains and exports a model, and checks the serving container locally without publishing an image or deploying to Azure.

```bash
go -C ci/tests test -v -count=1 -run '^TestDaggerPipeline$' .
```

## Running the code and generating the model artifact

### Dagger (same as CI)

Set the secrets as environment variables, then run the `release` function from the repository root using Dagger shell:

```bash
export GITHUB_TOKEN=<token with write:packages>
export AZURE_CLIENT_ID=<client-id>
export AZURE_CLIENT_SECRET=<client-secret>
export AZURE_TENANT_ID=<tenant-id>
export AZURE_SUBSCRIPTION_ID=<subscription-id>

dagger shell -c '
  release
    --owner=<github-user>
    --tag=<tag>
    --token=env://GITHUB_TOKEN
    --client-id=env://AZURE_CLIENT_ID
    --client-secret=env://AZURE_CLIENT_SECRET
    --tenant-id=env://AZURE_TENANT_ID
    --subscription-id=env://AZURE_SUBSCRIPTION_ID
    --deploy=false
  | model-directory
  | directory models/model
  | export ./models/model
'
```

Notes:

- `release` runs the full pipeline: load data (DVC) → train → export → publish the serving image to GHCR → (optionally) deploy to Azure → smoke test. Data is pulled automatically; no manual download is needed.
- The model lands in `./models/model`.
- `--deploy=false` skips the Azure deployment and smoke test, but the Azure arguments are still required parameters, so pass placeholder values if you have no Azure credentials. The publish step always runs, so `GITHUB_TOKEN` must be a token that can push packages (`write:packages`) to `ghcr.io/<owner>`.
- The easiest way to get the model artifact without any local setup is to run the **CI** workflow in GitHub Actions (Actions → CI → *Run workflow*) and download the `model` artifact from the run. Otherwise, if running locally the model artifact will be in `./models/model`.
