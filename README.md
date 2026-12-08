# linkcheck Go Project

Обходит сайт по ссылкам и показывает битые страницы, редиректы и коды ответов.

```bash
go run . -url https://example.com
```

```
https://example.com            200   41ms
https://example.com/docs        200   58ms
https://example.com/old-page    404   33ms   broken

total 12 | ok 9 | redirect 1 | broken 2 | error 0 | 1.4s
```

## Установка

```bash
git clone https://github.com/AlbertTesar/go-learn.git
cd go-learn/linkcheck
go build -o linkcheck.exe .
```

Go 1.21 или новее.

## Использование

```bash
./linkcheck -url https://example.com -v
./linkcheck -url https://example.com -workers 16 -depth 3
./linkcheck -url https://example.com -json report.json
./linkcheck -url https://a.ru -url https://b.ru -same-host=false
```

### Флаги

| флаг | по умолчанию | описание |
|---|---|---|
| `-url` | — | стартовый адрес, можно указывать несколько раз |
| `-workers` | `8` | количество страниц, проверяемых одновременно |
| `-depth` | `2` | глубина обхода от стартовых ссылок |
| `-same-host` | `true` | не уходить на другие домены |
| `-timeout` | `3m` | общий лимит времени на прогон |
| `-retries` | `2` | повторы при сетевой ошибке или 5xx |
| `-backoff` | `400ms` | базовая задержка между повторами |
| `-json` | — | путь к файлу с полным отчётом |
| `-v` | `false` | печатать каждую ссылку по мере обработки |

### Exit-коды

| код | значение |
|---|---|
| `0` | всё чисто |
| `1` | есть битые ссылки |
| `2` | ошибка аргументов или записи файла |
| `3` | таймаут |
| `130` | прервано по Ctrl+C |

Из-за кода `1` утилиту можно вешать прямо на CI:

```yaml
- run: ./linkcheck -url https://example.com -depth 3
```

## Как это работает

```
main.go ──► crawler.Run(ctx, start)
                 │
                 ├─ queue (FIFO под мьютексом + sync.Cond)
                 │     ▲                    │
                 │     └──── воркер N ◄─────┤
                 │           │             │
                 │        fetcher      results chan ──► main
                 └─ report (текст / JSON)
```

Пул воркеров берёт URL из очереди, каждый посещается один раз. Ссылки из HTML
вытаскиваются регуляркой. Редиректы считаются вручную через `CheckRedirect`.
Отмена идёт через `context`.

### Структура

```
internal/model/     структуры и статусы, про HTTP ничего не знают
internal/fetcher/   один запрос: таймаут, ретраи, счётчик редиректов, разбор ссылок
internal/crawler/   очередь задач, пул воркеров, дедупликация, отмена
internal/report/    сводка, текст, JSON
```

## Тесты

```bash
go test ./...
go test ./internal/crawler/ -race -v
```

Тесты поднимают `httptest`-сервер и не ходят в интернет. Проверяются битая
ссылка, цикл `a -> b -> a` на дедупликацию, глубина обхода, отмена контекста
и `-same-host`.

## Заметки по реализации

**Deadlock.** Воркер писал результат прямо в канал с буфером `workers*2`.
Consumer читает его позже, буфер кончался, воркеры блокировались на отправке —
и `wg.Wait()` не возвращался. Теперь результаты копятся в `pending` под мьютексом,
а в канал их перекладывает отдельный передатчик (`forward`).

**Зависшие воркеры.** Счётчик живых задач в очереди учитывал и отложенные задачи,
и те, что уже в работе. Уменьшать надо было ровно на единицу — иначе `live` рос
дважды и воркеры засыпали в `cond.Wait()` при пустой очереди навсегда.
