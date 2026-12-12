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

## Локальный запуск

Укажите ИНН и пароль личного кабинета в `.env`.

```dotenv
NPD_INN=123456789012
NPD_PASSWORD=
```

```bash
tools/run.sh
```

API доступен на `http://127.0.0.1:17041`. Проверить связь с «Моим налогом» можно запросом истории чеков.

```bash
bash tools/test-get-payments.sh       # 10 последних чеков
bash tools/test-get-payments.sh 5 10  # 5 чеков со смещением 10
```

## В своём Docker Compose

```yaml
services:
  npd-gateway:
    image: ghcr.io/tupinumboor/npd-gateway:latest
    restart: unless-stopped
    environment:
      NPD_INN: ${NPD_INN:?}
      NPD_PASSWORD: ${NPD_PASSWORD:?}
      NPD_DEVICE_ID: "000000000000000000001"
      NPD_PAYMENT_TYPE: WIRE
      DEBUG_LOGS: "false"
```

`NPD_DEVICE_ID` — идентификатор из 21 символа. Сохраняйте его при перезапусках. Для наличных используйте `CASH`. `DEBUG_LOGS=true` включает подробные HTTP-логи.

```bash
docker compose up -d npd-gateway
```

Из той же сети Compose API доступен по адресу `http://npd-gateway:8080`.

## API

| Метод и путь | Запрос | Ответ |
| --- | --- | --- |
| `GET /health` | — | `200 {"status":"ok"}`, локальная проверка процесса |
| `POST /v1/receipts` | `{"name":"Пакет кредитов для Шуры","amount":"19.00","operation_time":"2026-11-20T12:30:00Z"}` | `201`, JSON с полями `id` и `url` |
| `GET /v1/receipts?limit=10&offset=0` | `limit` от 1 до 100, `offset` от 0 | `200`, JSON ФНС, сортировка по времени операции от новых к старым |
| `GET /v1/receipts/{id}` | — | `200`, JSON чека от ФНС |
| `POST /v1/receipts/{id}/cancel` | `{"reason":"mistake"}` или `{"reason":"refund"}` | `200` с JSON ФНС или `204` при пустом ответе |

Выпуск рассчитан на одну позицию и покупателя-физлицо. Сумма передаётся десятичной строкой в рублях, время операции — в RFC 3339.

При успешном выпуске `url` содержит готовую ссылку на печатную форму чека. Её можно отправить пользователю.

```json
{"id":"receipt-1","url":"https://lknpd.nalog.ru/api/v1/receipt/123456789012/receipt-1/print"}
```

Шлюз авторизуется в ФНС при каждом запросе к чекам. При потере ответа на выпуск или аннулирование шлюз пишет `ERROR` и возвращает `502 {"error":"outcome_unknown"}`. Сверка результата выполняется вызывающей стороной.

## Логи

```text
[2026-12-06T03:30:14.608Z] [INFO] Started npd-gateway (version=dev)
[2026-12-06T03:30:15.614Z] [DEBUG] APP -> GATEWAY | GET /health -> HTTP 200 (0s)
[2026-12-06T03:30:16.450Z] [ERROR] GATEWAY -> NPD | POST /income -> timeout (20s)
```
