<!-- README.md -->

# NPD Gateway

![banner](docs/banner.avif)

![Latest Release](https://img.shields.io/github/v/release/TupiNUMBooR/npd-gateway)
![Release Date](https://img.shields.io/github/release-date/TupiNUMBooR/npd-gateway)
![Build](https://img.shields.io/github/actions/workflow/status/TupiNUMBooR/npd-gateway/release.yml?label=build&logo=githubactions)

![Top Lang](https://img.shields.io/github/languages/top/TupiNUMBooR/npd-gateway?logo=go)
![License](https://img.shields.io/github/license/TupiNUMBooR/npd-gateway)

[GitHub](https://github.com/TupiNUMBooR/npd-gateway) | [GHCR](https://github.com/users/TupiNUMBooR/packages/container/package/npd-gateway)

HTTP-шлюз к «Моему налогу» для выпуска, чтения и аннулирования чеков НПД.

## Запуск

Создайте `.env` рядом с `compose.yml`.

```dotenv
NPD_INN=123456789012
NPD_DEVICE_ID=000000000000000000001
NPD_PASSWORD=
NPD_PAYMENT_TYPE=WIRE
DEBUG_LOGS=false
```

Укажите ИНН из 12 цифр, ID устройства и пароль ЛК. Тип оплаты можно задать как `WIRE` (по умолчанию) или `CASH`.

`docker compose up --build` запускает сервис на `127.0.0.1:17041`. Для вызовов из контейнеров общей сети используйте `http://npd-gateway:8080`. Доступ к HTTP API определяется сетевой конфигурацией.

## API

| Метод и путь | Запрос | Ответ |
| --- | --- | --- |
| `GET /health` | — | `200 {"status":"ok"}`, локальная проверка процесса |
| `POST /v1/receipts` | `{"name":"Пакет кредитов для Шуры","amount":"19.00","operation_time":"2026-11-20T12:30:00Z"}` | `201 {"id":"..."}` |
| `GET /v1/receipts?limit=10&offset=0` | `limit` от 1 до 100, `offset` от 0 | `200`, JSON ФНС, сортировка по времени операции от новых к старым |
| `GET /v1/receipts/{id}` | — | `200`, JSON чека от ФНС |
| `POST /v1/receipts/{id}/cancel` | `{"reason":"mistake"}` или `{"reason":"refund"}` | `200` с JSON ФНС или `204` при пустом ответе |

Выпуск рассчитан на одну позицию и покупателя-физлицо. Сумма передаётся десятичной строкой в рублях, время операции — в RFC 3339.

Шлюз авторизуется в ФНС при каждом запросе к чекам. При потере ответа на выпуск или аннулирование шлюз пишет `ERROR` и возвращает `502 {"error":"outcome_unknown"}`. Сверка результата выполняется вызывающей стороной.

## Логи

`INFO` при запуске и остановке содержит версию. С `DEBUG_LOGS=true` пишутся входящие HTTP-запросы и успешные запросы к ФНС. Сбои запросов к ФНС пишутся как `ERROR` при любом уровне. В строке HTTP-лога есть метод, шаблон маршрута, результат и длительность.

```text
INFO  Started npd-gateway (version=dev)
DEBUG APP -> GATEWAY | GET /health -> HTTP 200 (0s)
DEBUG GATEWAY -> NPD | GET /receipt/{inn}/{id}/json -> HTTP 200 (42ms)
```
