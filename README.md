# HelpPlatform

Платформа автоматизации обработки обращений в службу технической поддержки. Проект написан на Go; для запуска используются Docker Compose, Docker Swarm или Kubernetes. Интерфейс и API доступны через Nginx.

## Быстрый запуск (Docker Compose)

Требуются Docker Engine и Docker Compose v2.

```powershell
Copy-Item .env.example .env
notepad .env
docker compose up --build -d
docker compose ps
```

В `.env` задайте `POSTGRES_PASSWORD` и `GRAFANA_ADMIN_PASSWORD`. В PowerShell случайный hex-пароль для текущей сессии можно получить так, затем вставить его в `.env`:

```powershell
$bytes = New-Object byte[] 32
$rng = [Security.Cryptography.RandomNumberGenerator]::Create()
$rng.GetBytes($bytes)
$password = ([BitConverter]::ToString($bytes) -replace "-", "").ToLowerInvariant()
$rng.Dispose()
$password
```

Hex-строка не требует URL-кодирования в строке подключения. Пароли из примера нельзя использовать в рабочем окружении.

- Приложение: <http://localhost:8080>
- API готовности: <http://localhost:8080/readyz>
- Prometheus: <http://localhost:9090>
- Grafana: <http://localhost:3000>, пользователь `admin`, пароль из `GRAFANA_ADMIN_PASSWORD`

Остановка без удаления данных:

```powershell
docker compose down
```

## Возможности приложения

- Создание и просмотр обращений через веб-форму и REST API.
- Автоматическая классификация по ключевым словам: `billing`, `technical`, `account`, `general`.
- Назначение команды поддержки и приоритета `urgent`, `high` или `normal`.
- Управление статусами `open`, `in_progress`, `resolved`.
- PostgreSQL — надёжное хранилище; Redis — очередь ускоренной доставки заданий воркеру. Воркер также периодически сверяет PostgreSQL, поэтому Redis не является единственным источником заданий.
- Проверки `/healthz`, `/readyz`; метрики Prometheus на `/metrics`.
- Ограничение размера и валидация входных данных; ответы JSON с явными HTTP-ошибками.

### REST API

Создать обращение:

```powershell
curl.exe -X POST http://localhost:8080/api/v1/tickets `
  -H "Content-Type: application/json" `
  -d '{"customer_name":"Ada Lovelace","email":"ada@example.com","subject":"Urgent: login error","description":"Cannot sign in to my account"}'
```

Список обращений и фильтрация:

```powershell
curl.exe "http://localhost:8080/api/v1/tickets?status=open&limit=20"
```

Получить обращение по UUID: `GET /api/v1/tickets/{id}`.

Изменить статус:

```powershell
curl.exe -X PATCH http://localhost:8080/api/v1/tickets/{id}/status `
  -H "Content-Type: application/json" `
  -d '{"status":"in_progress"}'
```

Создание возвращает `201 Created`. После асинхронной обработки поля `category`, `priority` и `assigned_team` заполняются воркером. Допустимые статусы: `open`, `in_progress`, `resolved`; параметр `limit` — от 1 до 100.

## Структура репозитория

```text
cmd/platform/               Точка входа API и фонового воркера
internal/automation/        Правила классификации и их тесты
internal/config/            Конфигурация через переменные окружения
internal/httpapi/            REST API, проверки готовности, метрики, UI
internal/store/              PostgreSQL-хранилище и создание схемы
internal/worker/             Фоновая обработка очереди
deployment/                  Конфигурация Nginx, Prometheus, Swarm, Kubernetes
docs/coursework-report.md    Текст курсовой работы
docs/presentation.html       Готовая презентация для защиты
.github/workflows/           CI и ручной CD для Docker Swarm
```

## Локальная разработка

Нужны Go 1.24+ и доступные PostgreSQL и Redis. Переменные окружения: `DATABASE_URL` (обязательная), `REDIS_ADDR` (по умолчанию `redis:6379`), `REDIS_PASSWORD` (необязательная), `APP_ROLE` (`api` или `worker`), `HTTP_ADDR` (по умолчанию `:8080`).

```powershell
go test ./...
go vet ./...
go run ./cmd/platform
```

Для локального запуска без контейнеров укажите, например, `REDIS_ADDR=localhost:6379`, `HTTP_ADDR=:8080` и `DATABASE_URL` с локальными реквизитами. Первый запуск создаёт таблицу обращений в PostgreSQL.

## Docker Swarm

На узле-менеджере установите Docker, выполните `docker swarm init`, затем в PowerShell:

```powershell
$bytes = New-Object byte[] 32
$rng = [Security.Cryptography.RandomNumberGenerator]::Create()
$rng.GetBytes($bytes)
$env:POSTGRES_PASSWORD = ([BitConverter]::ToString($bytes) -replace "-", "").ToLowerInvariant()
$rng.Dispose()
$env:IMAGE_NAME = "helpplatform"
$env:IMAGE_TAG = "latest"
.\scripts\deploy-swarm.ps1
docker stack services helpplatform
```

Стек разворачивает Nginx, два экземпляра API, воркер, PostgreSQL и Redis; порты PostgreSQL/Redis не публикуются наружу. Хранилища БД закреплены за узлом-менеджером. Для нескольких узлов используйте доступный всем узлам registry и задайте `IMAGE_NAME` на его образ. Не передавайте production-пароли в репозиторий.

GitHub CD настроен как ручной workflow `Deploy to Docker Swarm`. Для его выполнения нужен self-hosted GitHub Actions runner на Linux-узле-менеджере с метками `self-hosted`, `linux`, `x64`, `swarm-manager`, доступом к Docker Swarm и GitHub Container Registry. В GitHub Environment `production` задайте secret `POSTGRES_PASSWORD`; при необходимости добавьте variables `POSTGRES_USER` и `POSTGRES_DB`. Запускать workflow следует только после защиты environment и проверки прав runner.

## Kubernetes

Манифест `deployment/kubernetes.yaml` создаёт namespace, сервисы, приложения API/worker, gateway Nginx и PVC. Для установки:

```powershell
kubectl create namespace helpplatform --dry-run=client -o yaml | kubectl apply -f -
$bytes = New-Object byte[] 32
$rng = [Security.Cryptography.RandomNumberGenerator]::Create()
$rng.GetBytes($bytes)
$env:POSTGRES_PASSWORD = ([BitConverter]::ToString($bytes) -replace "-", "").ToLowerInvariant()
$rng.Dispose()
$env:DATABASE_URL = "postgres://helpplatform:$($env:POSTGRES_PASSWORD)@postgres:5432/helpplatform?sslmode=disable"
kubectl create secret generic helpplatform-secrets -n helpplatform `
  --from-literal=postgres-password="$env:POSTGRES_PASSWORD" `
  --from-literal=database-url="$env:DATABASE_URL"
kubectl create secret docker-registry ghcr-pull-secret -n helpplatform `
  --docker-server=ghcr.io --docker-username=<user> --docker-password=<read-packages-token>
kubectl apply -f deployment\kubernetes.yaml
```

Перед применением замените `ghcr.io/your-org/helpplatform:latest` в Deployment на опубликованный образ. Укажите адрес Kubernetes Service типа NodePort на порту `30080`. PVC требуют StorageClass, поддерживающий `ReadWriteOnce`; образ приложения должен быть доступен узлам кластера. Kubernetes Secret в приведённых командах должен создаваться из уникальных реквизитов целевого окружения, а не из примера.

## CI/CD и контроль качества

CI выполняет `go test -race ./...`, `go vet ./...` и сборку Docker-образа для каждого push и pull request. CD выполняется вручную на защищённом self-hosted runner: повторно проверяет Go-код, публикует образ в GHCR и обновляет Swarm stack. Для локального применения Kubernetes манифеста см. раздел выше.

