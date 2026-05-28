#!/usr/bin/env bash
set -euo pipefail

# Ensure script is executed from project root
cd "$(dirname "$0")"

function show_cert_instructions() {
  echo "=============================================================="
  echo "🔒  Apple Mail SSL/TLS Trust Setup Instructions  🔒"
  echo "=============================================================="
  echo "Because Apple Mail enforces strict App Transport Security (ATS),"
  echo "you MUST trust the self-signed certificate on your machine:"
  echo ""
  echo "👉 macOS Trust Steps (Keychain Access):"
  echo "  1. Drag '.certs/local.crt' into Keychain Access -> System Keychain."
  echo "  2. Double-click the 'localhost' certificate in Keychains."
  echo "  3. Expand 'Trust' and select 'Always Trust' for all options."
  echo "  4. Authenticate with your Mac password to save the changes."
  echo ""
  echo "👉 iOS / Simulator Trust Steps:"
  echo "  1. Drag '.certs/local.crt' onto your iOS simulator or device."
  echo "  2. Go to Settings -> Profile Downloaded -> Install."
  echo "  3. Navigate to Settings -> General -> About -> Certificate Trust Settings."
  echo "  4. Locate the certificate and toggle the trust switch 'ON'."
  echo "=============================================================="
}

# Check for help options
if [[ "${1:-}" == "--help" || "${1:-}" == "-h" ]]; then
  echo "🎭 Inbox Theater - Local Development Runner 🎭"
  echo "Usage: ./local.sh [options]"
  echo ""
  echo "Options:"
  echo "  --help, -h    Display options and self-signed certificate trust instructions."
  echo ""
  show_cert_instructions
  exit 0
fi

echo "==== Starting Local Mail Backend Development Setup ===="

# 1. Start local PostgreSQL with pgvector container if not already running
if ! docker ps -a --format '{{.Names}}' | grep -Eq "^mail-postgres$"; then
  echo "Spinning up new pgvector PostgreSQL container..."
  docker run --name mail-postgres \
    -e POSTGRES_DB=mail_backend \
    -e POSTGRES_USER=mail_admin \
    -e POSTGRES_PASSWORD=mail_secret \
    -p 5433:5432 \
    -d pgvector/pgvector:pg16
  echo "Waiting 5 seconds for PostgreSQL boot..."
  sleep 5
else
  if ! docker ps --format '{{.Names}}' | grep -Eq "^mail-postgres$"; then
    echo "Starting existing mail-postgres container..."
    docker start mail-postgres
    sleep 2
  else
    echo "Local mail-postgres container already running."
  fi
fi

# 2. Check and generate local self-signed SSL/TLS credentials if missing
mkdir -p .certs
CERT_FILE=".certs/local.crt"
KEY_FILE=".certs/local.key"

if [[ ! -f "$CERT_FILE" || ! -f "$KEY_FILE" ]]; then
  echo "Generating local self-signed SSL/TLS certificate in .certs/..."
  openssl req -x509 -newkey rsa:4096 -keyout "$KEY_FILE" -out "$CERT_FILE" -sha256 -days 365 -nodes \
    -subj "/CN=localhost" -addext "subjectAltName=DNS:localhost,IP:127.0.0.1" 2>/dev/null
  echo "Self-signed certificate created successfully!"
  show_cert_instructions
else
  echo "Local self-signed certificate already present in .certs/."
fi

# 2. Build local Go binaries
echo "Compiling Go binaries..."
mkdir -p bin
go build -o bin/mail-server ./cmd/mail-server
go build -o bin/mail-migrator ./cmd/mail-migrator

# 3. Inject mock local configuration environment variables
export DB_HOST="localhost"
export DB_PORT="5433"
export DB_USER="mail_admin"
export DB_PASSWORD="mail_secret"
export DB_NAME="mail_backend"
export EMBEDDING_PROVIDER="local"
export WEB_API_PORT="8080"
export SMTP_PORT="2525"
export IMAP_PORT="1143"
export ADMIN_EMAIL="admin@localhost"
export ADMIN_PASSWORD="adminsecret"

# Enforce generated self-signed credentials as the default for TLS support
export TLS_CERT_PATH="$(pwd)/.certs/local.crt"
export TLS_KEY_PATH="$(pwd)/.certs/local.key"

echo "==== Initialization Complete ===="
echo "SMTP Listening Port: 2525"
echo "IMAP Listening Port: 1143"
echo "Web Portal & Admin UI Port: http://localhost:8080"
echo "TLS Status: ENABLED using self-signed certificate in .certs/"
echo "Press Ctrl+C to terminate the mail server."

# 5. Start Go mail backend in foreground
./bin/mail-server
