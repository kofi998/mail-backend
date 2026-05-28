#!/usr/bin/env bash
set -euo pipefail

# Ensure script is executed from project root
cd "$(dirname "$0")"

CONFIG_FILE="config.json"

if [ ! -f "$CONFIG_FILE" ]; then
  echo "Error: $CONFIG_FILE parameter file not found."
  echo "Please copy config.json.template to config.json and fill in your GCP parameters."
  exit 1
fi

echo "Loading parameter configuration..."
# Parse config using basic python (builtin) to avoid jq dependencies on bare metal hosts
GCP_PROJECT=$(python3 -c "import json; print(json.load(open('$CONFIG_FILE')).get('gcp_project_id', ''))")
GAR_LOC=$(python3 -c "import json; print(json.load(open('$CONFIG_FILE')).get('gar_location', ''))")
GAR_REPO=$(python3 -c "import json; print(json.load(open('$CONFIG_FILE')).get('gar_repository', ''))")

if [ -z "$GCP_PROJECT" ] || [ -z "$GAR_LOC" ] || [ -z "$GAR_REPO" ]; then
  echo "Error: Missing configuration parameters in $CONFIG_FILE."
  exit 1
fi

# Define ko export repository target
export KO_DOCKER_REPO="${GAR_LOC}-docker.pkg.dev/${GCP_PROJECT}/${GAR_REPO}"

echo "Targeting Artifact Registry: $KO_DOCKER_REPO"
echo "Building and pushing mail-server via ko..."

# Run ko build with macOS-compatible base platform configuration
ko build --platform=linux/amd64 -B ./cmd/mail-server

echo "Build and push completed successfully."
