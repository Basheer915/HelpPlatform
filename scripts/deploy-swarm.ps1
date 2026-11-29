$ErrorActionPreference = "Stop"

if (-not $env:POSTGRES_PASSWORD) {
    throw "Set POSTGRES_PASSWORD to a long random value before deploying."
}
if (-not $env:DATABASE_URL) {
    $dbUser = if ($env:POSTGRES_USER) { $env:POSTGRES_USER } else { "helpplatform" }
    $dbName = if ($env:POSTGRES_DB) { $env:POSTGRES_DB } else { "helpplatform" }
    $env:DATABASE_URL = "postgres://${dbUser}:$($env:POSTGRES_PASSWORD)@postgres:5432/${dbName}?sslmode=disable"
}
if (-not $env:IMAGE_NAME) {
    $env:IMAGE_NAME = "helpplatform"
}
if (-not $env:IMAGE_TAG) {
    $env:IMAGE_TAG = "latest"
}

$swarmState = docker info --format '{{.Swarm.LocalNodeState}}'
if ($LASTEXITCODE -ne 0) {
    throw "Cannot reach Docker Engine."
}
if ($swarmState -ne "active") {
    throw "Initialize or join a Docker Swarm before deploying (docker swarm init)."
}
docker build -t "$($env:IMAGE_NAME):$($env:IMAGE_TAG)" .
if ($LASTEXITCODE -ne 0) { throw "Docker image build failed." }
docker stack deploy --with-registry-auth -c deployment\swarm.stack.yml helpplatform
if ($LASTEXITCODE -ne 0) { throw "Docker Swarm deployment failed." }
Write-Host "Deployment submitted. Check status with: docker stack services helpplatform"
