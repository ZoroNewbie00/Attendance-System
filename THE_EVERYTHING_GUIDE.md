# AttendSync — The Everything Guide

Welcome to the ultimate guide for **AttendSync**. This document covers exactly how to set up the environment, run the codebase locally, test everything, walk through the demo scenarios, and deploy it to production.

---

## 🏗️ Architecture & Tech Stack

AttendSync is a monorepo consisting of a high-performance backend and three specialized frontends:

1. **Go Backend** (`/internal`, `/cmd`): Handles the core business logic, proximity validation (haversine formula), real-time SSE streaming, and background workers. Exposed via REST and gRPC.
2. **Student PWA** (`/apps/student-pwa`): SvelteKit + TailwindCSS. A mobile-first Progressive Web App with offline attendance support and push notifications. Runs on port `3000`.
3. **Faculty Web** (`/apps/faculty-web`): SvelteKit + TailwindCSS. A tablet/desktop dashboard for professors to open sessions, view real-time attendance streams, and manage leave requests. Runs on port `3001`.
4. **Admin Web** (`/apps/admin-web`): SvelteKit + TailwindCSS. A management panel for university admins to oversee users, courses, hardware, and audit logs. Runs on port `3002`.

**Infrastructure:**
- **PostgreSQL 16**: Primary relational database.
- **Redis 7**: Caching, rate-limiting, and Pub/Sub for real-time events.
- **MinIO/S3**: Object storage for document uploads (e.g., medical certificates for leave).
- **Envoy Proxy**: gRPC-Web bridge for frontend-to-backend gRPC communication.

---

## 🛠️ 1. Prerequisites & Environment Setup

Before starting, ensure you have the following installed on your machine:
- **Go** (1.23+)
- **Node.js** (v20+)
- **pnpm** (`npm i -g pnpm`)
- **Docker** and **Docker Compose**

### Step 1: Install Dependencies
Run this at the root of the project to install all monorepo dependencies:
```bash
pnpm install
```

### Step 2: Generate Cryptographic Keys
The system requires JWT keys for authentication and VAPID keys for push notifications.

**1. Generate JWT Keys:**
```bash
node infra/scripts/generate-keys.mjs
```
*This creates `jwt_private.pem` and `jwt_public.pem` in `infra/secrets/`.*

**2. Generate VAPID Keys:**
```bash
npx web-push generate-vapid-keys
```
*Copy the outputted Public Key and Private Key for the next step.*

### Step 3: Configure Environment Variables
Copy the template to create your `.env` file:
```bash
cp .env.example .env
```
Open `.env` and fill in the following:
1. Paste the generated **VAPID_PUBLIC_KEY** and **VAPID_PRIVATE_KEY**.
2. Set **PUBLIC_VAPID_KEY** to the same public key.
3. (Optional) If you want real VPN/Proxy detection, add an `IP_INTEL_API_KEY` from ip-api.com.

---

## 🚀 2. Running the Codebase Locally

### Option A: The Full Docker Stack (Easiest)
You can boot up the entire system—databases, backend, and all 3 frontends—using Docker Compose.

```bash
docker compose up -d --build
```
*This will start everything. You can access:*
- Student PWA: `http://localhost:3000`
- Faculty Web: `http://localhost:3001`
- Admin Web: `http://localhost:3002`

### Option B: Hybrid Dev Mode (Recommended for Development)
To actively edit code, run the databases in Docker and the apps directly on your host machine.

**1. Start Infrastructure (Postgres, Redis, MinIO, Envoy):**
```bash
docker compose stop backend; docker compose up -d postgres redis minio envoy
```

**2. Run the Database Migrations:**
The Docker entrypoint automatically runs `infra/scripts/migrations/*.sql` on the first boot. If you need to manually apply them later, you can use `psql` or a GUI tool connecting to `localhost:5432`.

**3. Start the Go Backend:**
```bash
cd apps/backend && JWT_PRIVATE_KEY_PATH=../../infra/secrets/jwt_private.pem JWT_PUBLIC_KEY_PATH=../../infra/secrets/jwt_public.pem go run ./cmd/server
```
*The backend will boot up on port `8080` (gRPC) and `8081` (HTTP/REST).*
*Stopping the Docker backend first prevents it from occupying these ports while the local Go backend is running.*

**4. Start the Frontends:**
In a separate terminal, use Turborepo to boot all 3 SvelteKit apps simultaneously with hot-reloading:
```bash
pnpm dev
```

---

## 🧪 3. Testing Everything

AttendSync comes with a comprehensive testing suite.

### Running Backend Tests (Go)
To run unit and integration tests for the Go backend:
```bash
go test ./... -v
```

### Running Frontend Tests
To run SvelteKit checks and TypeScript type-checking across all apps:
```bash
pnpm check
```

### Load Testing (Burst Scenarios)
We use `k6` to simulate 65 students marking attendance simultaneously within a 3-second window to ensure no race conditions occur.

Make sure the backend is running, then execute:
```bash
k6 run infra/loadtest/attendance_burst.js
```
*Target metric: p95 response time < 500ms and 0% failure rate.*

---

## 🎬 4. Demo & Test Samples Guide

Here is a step-by-step walkthrough to demo the entire flow of AttendSync.

### Scenario: The Perfect Attendance Flow

**1. Log in as Admin (`http://localhost:3002`)**
- Create a test Faculty User.
- Create a test Student User.
- Create a Course (e.g., "CS301 - Data Structures").
- *Note: Since user creation is restricted to Admins, you must bootstrap this data in your DB if you don't have an initial admin account.*

**2. Start a Session as Faculty (`http://localhost:3001`)**
- Log in using the Faculty credentials.
- Click "Open Session" for CS301.
- You will be asked for your location. Allow the browser to access your GPS.
- A session is now live. You will see a real-time stream waiting for students to connect.

**3. Mark Attendance as a Student (`http://localhost:3000`)**
- Open the Student PWA. (Use a mobile simulator in Chrome DevTools for the best experience).
- Log in using the Student credentials.
- On the dashboard, you will see a LIVE indicator for CS301.
- Click "Mark". 
- **Spoofing Check:** If you deny location access or if your simulated location is more than 50 meters away from the Faculty's location, the system will reject the request.
- Ensure your browser's simulated location (Sensors tab in DevTools) matches the Faculty's location.
- The UI will show "Success!", and on the Faculty dashboard, the student will instantly appear in the "Present" column via Server-Sent Events (SSE).

### Scenario: Offline Mode (PWA Edge Case)
1. While the session is open, go to the Network tab in DevTools for the Student PWA and set it to **Offline**.
2. Click "Mark Attendance".
3. The PWA will store the request in IndexedDB and queue a Background Sync.
4. Set the Network back to **Online**.
5. The service worker will automatically sync the request to the backend.

### Scenario: Leave Request
1. On the Student PWA, navigate to the "Leave" tab.
2. Submit a leave request with a reason and optionally attach a medical document (handled via MinIO).
3. Switch to the Faculty Dashboard, navigate to the "Leave Approvals" tab, and Approve the request.
4. The student's attendance for that day will correctly reflect `EXCUSED` instead of `ABSENT`.

---

## ☁️ 5. Deployment Guide

### Building for Production
To build the Go backend binary:
```bash
go build -o bin/server cmd/server/main.go
```

To build the optimized frontend Node.js bundles:
```bash
pnpm build
```
*(This builds all apps concurrently using Turborepo and places the output in `.svelte-kit/output` for each app).*

### Docker Images
You can build standalone production images for each component:
```bash
docker build -f infra/docker/backend.Dockerfile -t attendsync-backend:latest .
docker build -f infra/docker/student-pwa.Dockerfile -t attendsync-student-pwa:latest .
docker build -f infra/docker/faculty-web.Dockerfile -t attendsync-faculty-web:latest .
docker build -f infra/docker/admin-web.Dockerfile -t attendsync-admin-web:latest .
```

### Kubernetes (Helm)
For production-grade deployment, we provide a complete Helm chart inside `infra/helm/attendsync/`.

1. Update `infra/helm/attendsync/values-prod.yaml` with your production domains, Let's Encrypt cluster issuer details, and DB credentials.
2. Install the chart:
```bash
helm upgrade --install attendsync ./infra/helm/attendsync -f ./infra/helm/attendsync/values-prod.yaml -n attendsync --create-namespace
```
*This provisions the Deployment, HPA (autoscaling 3-12 replicas), Ingress, Services, and Prometheus PodMonitors.*

---

## 🔑 6. Important Variables to Modify for Production

When going live, you **must** override these default environment variables:

| Variable | Description |
|---|---|
| `ENV` | Set to `production` to enforce strict security checks and concise logging. |
| `POSTGRES_PASSWORD` | Replace the default development password. |
| `JWT_PRIVATE_KEY_PATH` | Use securely mounted Kubernetes Secrets. |
| `VAPID_*` Keys | Generate fresh keys for production to prevent spoofed push notifications. |
| `IP_INTEL_API_KEY` | Use a paid tier of IPQualityScore or IP-API for accurate VPN detection. |
| `S3_ENDPOINT` | Point to an actual AWS S3 bucket instead of local MinIO. |
| `*_URL` | Update `STUDENT_PWA_URL`, `FACULTY_WEB_URL`, and `ADMIN_WEB_URL` to your real domains (e.g., `https://student.attendsync.com`) for CORS rules. |

Enjoy building and scaling with AttendSync!
