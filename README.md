# 🎭 Inbox Theater - Go-Based Mail Backend Server

Inbox Theater is a modern, high-performance, Kubernetes-native Go mail server. Designed as a scalable drop-in replacement for traditional IMAP4 and SMTP mail servers, it stores mail metadata, flags, custom categories, and raw MIME streams directly in PostgreSQL. Additionally, it integrates the PostgreSQL `pgvector` extension for advanced email body vectorization and semantic search indexing.

Stateless pods communicate changes in real-time across GKE replicas via PostgreSQL `LISTEN/NOTIFY` triggers, waking up active IMAP `IDLE` sessions immediately so clients receive new messages instantly.

---

## 1. Project Directory Structure

The repository follows a clean, modular Go layout:

* **`cmd/`**: Entrypoints for compiled executables.
  * `mail-server/`: Boots the SMTP, IMAP, and HTTP Web/REST API engines.
  * `mail-migrator/`: CLI tool to migrate old mailboxes from external IMAP servers.
* **`internal/`**: Core server layers.
  * `auth/`: BCrypt hashing, API key creation, and group/team RBAC ACL visibilities.
  * `db/`: Database pools connection management and automatically embedded startup migrations.
  * `imap/`: Customized Go-IMAP v1 backend, user, and mailbox schema mapping routines.
  * `smtp/`: Socket receivers, enmime MIME parsers, and DB message writes.
  * `rules/`: logical trigger condition processors (webhooks and Gemini AI summary actions).
  * `web/`: Chi REST API router and static HTML/CSS/JS frontend files embedding (located inside `internal/web/static/`).
* **`k8s/`**: Kubernetes GKE production manifests.

---

## 2. Fast Start (Local Docker Development)

If you have a local Docker daemon active on your machine, you can spin up the entire sandbox with a single command:

```bash
./local.sh
```

### What this script automates:
1. **Postgres & pgvector Database**: Pulls and boots the `pgvector/pgvector:pg16` container, exposing port `5433` locally to avoid system port collisions.
2. **TLS Certificate Provisioning**: Automatically generates a self-signed TLS/SSL certificate inside `.certs/` to enable encrypted SMTP/IMAP connections out-of-the-box.
3. **Binary Compilations**: Compiles both Go executables into the `/bin` directory.
4. **Environment Injection**: Exports configuration ports, DB coordinates, and TLS paths.
5. **Bootstrap Admin**: Automatically provisions a default Administrator account if the database users table is empty.

### Default Credentials
* **User Portal & Admin UI**: http://localhost:8080
* **Email**: `admin@localhost`
* **Password**: `adminsecret`
* **Role**: `admin`

---

## 3. Configuration Options (Environment Variables)

The Go backend (`cmd/mail-server`) looks for the following environment variables. If left undefined, it falls back to standard sandbox parameters:

| Variable | Default Value | Description |
| :--- | :--- | :--- |
| **`DB_HOST`** | `localhost` | Hostname of the PostgreSQL server. |
| **`DB_PORT`** | `5433` | Port of the PostgreSQL server (uses `5433` in development to avoid collisions). |
| **`DB_USER`** | `mail_admin` | Username for database authentication. |
| **`DB_PASSWORD`** | `mail_secret` | Password for database authentication. |
| **`DB_NAME`** | `mail_backend` | Target database catalog name. |
| **`SMTP_PORT`** | `2525` | Port the SMTP server listens on (Port 25 in production GKE). |
| **`IMAP_PORT`** | `1143` | Port the IMAP server listens on (Port 143/993 in production GKE). |
| **`WEB_API_PORT`**| `8080` | Port the HTTP Router API & static UI listens on. |
| **`TLS_CERT_PATH`**| *(Empty)* | Path to SSL/TLS certificate (PEM format) for SMTPS/IMAPS. |
| **`TLS_KEY_PATH`** | *(Empty)* | Path to private SSL/TLS key (PEM format) for SMTPS/IMAPS. |
| **`GEMINI_API_KEY`**| *(Empty)* | API Key to connect Rule Webhook AI Summary generator to Vertex/Gemini APIs. |
| **`ADMIN_EMAIL`** | `admin@localhost` | Email address for the automatically bootstrapped administrator account. |
| **`ADMIN_PASSWORD`**| `adminsecret` | Password for the automatically bootstrapped administrator account. |

---

## 4. Commands & Command-Line Interfaces (CLI)

### 1. Mail Server Daemon (`mail-server`)
Once compiled, you can run the server directly:
```bash
./bin/mail-server
```
It accepts environment overrides as detailed in the Configuration section.

### 2. Client-Side Migrator CLI (`mail-migrator`)
The migrator connects to any source IMAP server (e.g. Gmail, Outlook, Exchange, legacy servers) and streams the folder directory hierarchies and message streams directly to the target Go IMAP backend via standard `APPEND` protocols.

It uses a local `migration_progress.json` to prevent duplicates and support clean resumes if interrupted.

```bash
./bin/mail-migrator [options]
```

#### Available CLI Options:
* **`-src-host`** *(Required)*: Source IMAP host and port (e.g. `imap.gmail.com:993`).
* **`-src-user`** *(Required)*: Email username on the source IMAP server.
* **`-src-pass`** *(Required)*: Account password or app-specific passcode on the source IMAP server.
* **`-tgt-host`** *(Optional)*: Target Go IMAP host and port. Defaults to `localhost:1143`.
* **`-tgt-user`** *(Required)*: Target email username.
* **`-tgt-pass`** *(Required)*: Target account password.

#### Example Command:
```bash
./bin/mail-migrator \
  -src-host imap.gmail.com:993 \
  -src-user legacy-account@gmail.com \
  -src-pass "your-app-passcode" \
  -tgt-host localhost:1143 \
  -tgt-user new-account@yourdomain.com \
  -tgt-pass "newpassword123"
```

---

## 5. Deployment Options (Kubernetes & GKE)

The mail backend is fully pre-configured to build using `ko` on macOS and deploy directly onto Google Kubernetes Engine (GKE).

### Build Pipeline Setup
1. **Config Parameters**: Copy `config.json.template` into a custom parameter file `config.json`:
   ```bash
   cp config.json.template config.json
   ```
2. **GAR Target**: Open `config.json` (which is globally shielded from Git commits by `.gitignore`) and insert your parameters:
   ```json
   {
     "gcp_project_id": "your-gcp-project-1234",
     "gar_location": "us-central1",
     "gar_repository": "mail-server-repo"
   }
   ```
3. **Build & Push**: Run the GKE- Artifact Registry build script:
   ```bash
   ./go-build.sh
   ```
   This automatically logs target GAR locations, compiles static, distroless debian-static base images using CGO disabled compilation properties, and pushes them directly.

### Kubernetes Manifests Application
Once compiled, you can apply GKE-optimized yaml settings under `k8s/`:
```bash
kubectl apply -f k8s/postgres-statefulset.yaml
kubectl apply -f k8s/app-deployment.yaml
kubectl apply -f k8s/services.yaml
```

---

## 6. How to Modify Defaults & Admin Password

### Default Administrator Provisioning
The automatic creation of the first administrator account is designed to make local developer testing smooth and immediate. It is defined directly inside:
```
cmd/mail-server/main.go (inside function bootstrapAdmin)
```

1. **Trigger Condition**: During server start, the engine queries the `users` table. If the database user count is exactly `0`, the bootstrap function creates the defaults.
2. **Modifying Defaults**: Set the `ADMIN_EMAIL` and `ADMIN_PASSWORD` environment variables in your runtime configuration (in `local.sh` or inside the Kubernetes deployment manifests). If not defined, they fall back to the secure local defaults (`admin@localhost` and `adminsecret`).
3. **Post-Deployment Updates**:
   - To update passwords in production, users can log into the embedded Web Portal (Settings Panel) and update credentials via dynamic cryptographical hashing methods.
   - Alternatively, admins can create other accounts and toggle operational setups (like `allow_self_provisioning`) straight from the interactive browser Admin Operational Console.

---

## 7. Apple Mail Compatibility & Self-Signed Certificates Guide

To run local developer tests using Apple Mail on macOS or iOS with maximum performance, battery saving (via Push IMAP IDLE), and implicit TLS encryption, follow this configuration guide.

### 1. Generating a Self-Signed Certificate

> [!TIP]
> The local runner script `./local.sh` now automatically performs certificate generation and environment exports for you into the `.certs/` folder on startup!

If you want to manually generate local certs:
```bash
openssl req -x509 -newkey rsa:4096 -keyout local.key -out local.crt -sha256 -days 365 -nodes \
  -subj "/CN=localhost" -addext "subjectAltName=DNS:localhost,IP:127.0.0.1"
```
Export the environment variables to boot `mail-server` with TLS support:
```bash
export TLS_CERT_PATH="$(pwd)/local.crt"
export TLS_KEY_PATH="$(pwd)/local.key"
./bin/mail-server
```

### 2. Importing & Trusting Certificates on macOS
Because Apple Mail enforces strict **App Transport Security (ATS)** guidelines, it will refuse connection attempts to self-signed ports unless the certificate is manually trusted:
1. Open the **Keychain Access** app on your Mac.
2. Drag and drop the generated `local.crt` file into the **System** or **login** keychain.
3. Double-click the imported certificate (named `localhost` or your custom subject common name).
4. Expand the **Trust** section.
5. Change the selection for "When using this certificate" to **Always Trust**.
6. Close the window and enter your macOS administrator password to save the changes.

### 3. Importing & Trusting Certificates on iOS
To test local mail delivery on an iPhone or iPad simulator/device:
1. Transfer the `local.crt` file to the device (via AirDrop, email attachment, or local web hosting).
2. Tap the certificate file to open it. iOS will download it as a **Configuration Profile**.
3. Go to **Settings** > **Profile Downloaded** (or **General** > **VPN & Device Management**).
4. Tap the downloaded profile and select **Install** in the top-right corner. Confirm with your passcode.
5. Critical step: Navigate to **Settings** > **General** > **About** > **Certificate Trust Settings** (at the very bottom).
6. Under "Enable full trust for root certificates", locate the root certificate and toggle the switch to **On**.

### 4. Apple Mail Client App Settings
When adding the account in Apple Mail, configure these parameters to avoid dynamic protocol negotiation bugs:
1. Go to **Mail** > **Settings** (or **Preferences**) > **Accounts** > **Server Settings**.
2. **Incoming Mail Server (IMAP)**:
   - Host Name: `localhost` (or the IP where `mail-server` is running)
   - Port: `993` (or your mapped local TLS port, e.g. `1143`)
   - Use TLS/SSL: **Checked** (Implicit TLS)
   - Uncheck **"Automatically manage connection settings"**.
3. **Outgoing Mail Server (SMTP)**:
   - Port: `587` (or `2525`)
   - Use TLS/SSL: **Checked** (STARTTLS/TLS)
   - Uncheck **"Automatically manage connection settings"**.
4. **IMAP Path Prefix**: If you experience folders loop sync behaviors on folders navigation, enter `INBOX` into the **IMAP Path Prefix** field under the Account's Advanced settings panel.
