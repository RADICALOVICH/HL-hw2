# ДЗ2. Микросервис пользователей на Go

Сервис предоставляет HTTP API для управления пользователями и пишет журнал изменений в S3-совместимое хранилище Silo. Docker Compose поднимает один прикладной сервис и хранилище. API доступен на `http://localhost:8080`, консоль Silo — на `http://localhost:9001`.

[Отчёт по ДЗ2 (PDF)](<docs/Отчёт ДЗ2.pdf>)

## Запуск

```sh
docker compose up -d --build --wait
docker compose ps
curl -fsS http://localhost:8080/api/users
```

Для запуска понадобится Docker с Compose v2. Dockerfile собирает приложение в `golang:1.26-alpine`. Для нагрузочной проверки установите `wrk`, для примеров CRUD ниже понадобится `jq`.

## Проверка CRUD

```sh
base=http://localhost:8080

# GET /api/users → 200, при первом запуске []
curl -fsS "$base/api/users"

# POST /api/users → 201, ответ содержит назначенный id
created=$(curl -fsS -X POST "$base/api/users" \
  -H 'Content-Type: application/json' \
  -d '{"name":"Ирина","email":"irina@example.com"}')
printf '%s\n' "$created"
id=$(printf '%s\n' "$created" | jq -er .id)

# GET /api/users/{id} → 200
curl -fsS "$base/api/users/$id"

# PUT /api/users/{id} → 200
curl -fsS -X PUT "$base/api/users/$id" \
  -H 'Content-Type: application/json' \
  -d '{"name":"Ирина Петрова","email":"irina.petrova@example.com"}'

# DELETE /api/users/{id} → 204
curl -sS -i -X DELETE "$base/api/users/$id"
curl -sS -i "$base/api/users/$id" # → 404 после удаления
```

Сервис проверяет ID, обязательные поля, формат email и ограничивает размер JSON до 4096 байт. Пользователи хранятся в памяти под `sync.RWMutex`. При пересоздании контейнера список пуст, счётчик ID начинается с 1.

## Журнал операций в Silo

После успешных `POST`, `PUT` и `DELETE` фоновая горутина записывает отдельный JSON-объект с действием `CREATE`, `UPDATE` или `DELETE`, `user_id` и временем UTC. Бакет `user-audit` создаётся при запуске API. Объекты сохраняются в томе `audit-data` под префиксом `audit/год/месяц/день/`.

Откройте консоль `http://localhost:9001` и войдите с локальными учётными данными из `docker-compose.yml`. Альтернатива через CLI:

```sh
docker compose exec -T silo mcli alias set hw2 http://127.0.0.1:9000 hw2-audit hw2-audit-local-secret
docker compose exec -T silo mcli ls --recursive hw2/user-audit/audit/
```

Если значения `S3_ACCESS_KEY` и `S3_SECRET_KEY` переопределены, передайте их при создании CLI-алиаса и входе в консоль. Очередь в памяти вмещает 256 ожидающих событий. При заполнении API возвращает `503` до изменения пользователя. Горутина записывает результат в структурированный лог и повторяет загрузку с тем же ключом до трёх попыток по две секунды. При штатном завершении сервис дожидается очереди до 12 секунд. Длительный сбой S3 или аварийная остановка могут привести к потере события, оставшегося в очереди.

## Два прогона wrk

Лимитер общий для API. `RATE_LIMIT` и `RATE_BURST` передаются через `docker-compose.yml`. Значения по умолчанию — 1000 запросов/с и 100 токенов. Каждый сценарий пересоздаёт контейнер API, сохраняя бакет Silo.

### Прогон 1. Производительность

```sh
RATE_LIMIT=1000000 RATE_BURST=100 docker compose up -d --build --force-recreate --wait api
wrk -t2 -c20 -d30s http://localhost:8080/api/users
```

Критерии — `Requests/sec > 1000`, `Latency Avg < 10 ms`, отсутствие строк `Socket errors` и `Non-2xx`.

### Прогон 2. Срабатывание лимитера

```sh
RATE_LIMIT=1000 RATE_BURST=100 docker compose up -d --no-deps --force-recreate --wait api
wrk -t2 -c20 -d10s http://localhost:8080/api/users
curl -fsS http://localhost:8080/metrics | grep '^http_requests_total.*status="429"'
```

В выводе `wrk` ожидается строка `Non-2xx responses`, а в `/metrics` — положительный счётчик с `method="GET"`, `endpoint="/api/users"` и `status="429"`. Сам `/metrics` доступен во время срабатывания лимитера.

## Метрики Prometheus

```sh
curl -fsS http://localhost:8080/metrics
```

- RPS: `sum(rate(http_requests_total[1m]))`.
- RPS ошибочных ответов API: `sum by (status) (rate(http_requests_total{status=~"[45].."}[1m]))`.
- Средняя задержка: `sum(rate(http_request_duration_seconds_sum[1m])) / sum(rate(http_request_duration_seconds_count[1m]))`.

`endpoint` содержит шаблон маршрута, например `/api/users/{id}`. Для неопознанных маршрутов используется `unmatched`. Чтобы остановить приложения и сохранить S3-объекты, выполните `docker compose down`.
