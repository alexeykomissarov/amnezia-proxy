# amnezia-proxy

Локальный HTTP-прокси для macOS, который отправляет запросы выбранных приложений через AmneziaWG. Укажите в приложении `127.0.0.1:8080`. Остальные программы продолжат пользоваться обычным подключением.

Прокси и сетевой стек работают в одном процессе. Для запуска не требуются `sudo`, системный VPN или установленный клиент Amnezia. Программа не создаёт интерфейс `utun` и не меняет маршруты, DNS или настройки прокси macOS.

```text
Приложение → HTTP / CONNECT → 127.0.0.1:8080 → gVisor → AmneziaWG → Интернет
```

## Установка

Скачайте архив и `SHA256SUMS` из [последнего релиза](https://github.com/alexeykomissarov/amnezia-proxy/releases/latest). Для Apple Silicon нужен архив `darwin_arm64`, для Intel — `darwin_amd64`. Проверить архитектуру можно командой `uname -m`.

Для установки через терминал с GitHub CLI и Homebrew выполните в пустом каталоге следующие команды.

```sh
arch=$(uname -m)
if [ "$arch" = x86_64 ]; then arch=amd64; fi
gh release download --repo alexeykomissarov/amnezia-proxy \
  --pattern "*_darwin_${arch}.tar.gz" --pattern SHA256SUMS
grep "_darwin_${arch}.tar.gz$" SHA256SUMS | shasum -a 256 -c - &&
  tar -xzf amnezia-proxy_*_darwin_${arch}.tar.gz &&
  install -m 755 amnezia-proxy "$(brew --prefix)/bin/amnezia-proxy"
amnezia-proxy --version
```

Если загрузили файлы вручную, пропустите команду `gh release download`. Готовые сборки не прошли нотариальное заверение Apple. Можно также [собрать утилиту из исходников](#сборка-из-исходников).

## Первый запуск

Нужен экспортированный профиль AmneziaWG в формате `.conf`. Подставьте путь к своему файлу.

```sh
amnezia-proxy --config ~/Downloads/amnezia.conf --verbose
```

В нужном приложении выберите тип прокси **HTTP**, хост **127.0.0.1** и порт **8080**. Если для HTTPS есть отдельное поле, укажите тот же HTTP-прокси. URL для обоих протоколов — `http://127.0.0.1:8080`. Авторизация не нужна. HTTPS работает через `CONNECT`, TLS-соединение устанавливает само приложение.

Оставьте терминал открытым. Для остановки нажмите **Ctrl+C**.

## Запуск без параметров

При первом создании настроек скопируйте профиль в каталог пользователя. Если там уже есть профиль или настройки, сохраните их перед заменой.

```sh
dir="$HOME/.config/amnezia-proxy"
mkdir -p "$dir"
chmod 700 "$dir"
install -m 600 ~/Downloads/amnezia.conf "$dir/amnezia.conf"
cat > "$dir/config.json" <<'JSON'
{
  "profile": "amnezia.conf",
  "listen": "127.0.0.1:8080",
  "dial_timeout": "20s",
  "verbose": false
}
JSON
chmod 600 "$dir/config.json"
```

Теперь из любого каталога можно запустить любую из этих команд.

```sh
amnezia-proxy
amnezia-proxy --verbose
amnezia-proxy --listen 127.0.0.1:8888
```

Файл [config.example.json](config.example.json) содержит только настройки приложения. Ключи остаются в профиле. Можно указать существующий профиль по абсолютному пути или через `~/`. Относительный путь в JSON отсчитывается от каталога файла настроек, в командной строке — от текущего каталога.

| Параметр | Поле JSON | Назначение |
|---|---|---|
| `--settings` | — | Путь к JSON, по умолчанию `~/.config/amnezia-proxy/config.json` |
| `--config` | `profile` | Путь к профилю AmneziaWG |
| `--listen` | `listen` | Локальный IP и порт, по умолчанию `127.0.0.1:8080` |
| `--dial-timeout` | `dial_timeout` | Время на DNS и установку исходящего соединения, по умолчанию `20s` |
| `--verbose` | `verbose` | События handshake, методы и хосты запросов, счётчики при выходе |
| `--help`, `--version` | — | Справка и версия |

Флаги имеют приоритет над JSON. Для временного отключения подробного журнала используйте `--verbose=false`. После правки файла перезапустите процесс.

## Проверка

В другом окне терминала выполните запрос без прокси и через него.

```sh
curl --noproxy '*' https://api.ipify.org
curl --noproxy '' -x http://127.0.0.1:8080 https://api.ipify.org
curl --noproxy '' -x http://127.0.0.1:8080 -I http://example.com/
```

Внешние IP могут совпадать, например при общем выходе в интернет. Для диагностики запустите прокси с `--verbose`, сделайте запросы и остановите его. Проверьте `handshake=true` и счётчики `sent` и `received`. Сообщение о том, что порт открыт, само по себе не подтверждает handshake.

| Симптом | Что проверить |
|---|---|
| `address already in use` | Остановите предыдущий процесс или выберите другой порт через `--listen`. |
| `cannot resolve AmneziaWG Endpoint` | Проверьте адрес сервера и доступность DNS в macOS. |
| `502` или `504` | Проверьте handshake, доступность UDP-сервера, DNS и `AllowedIPs` в профиле. |
| Запросы обходят прокси | Проверьте исключения приложения, `NO_PROXY` и отдельную настройку для HTTPS. |

## Совместимость и ограничения

- Поддерживается один блок `[Interface]` и один `[Peer]`. Нужны `Address`, `DNS` с IP-адресами серверов, `PrivateKey`, `PublicKey`, `Endpoint` и `AllowedIPs`. Поддерживаются `PresharedKey`, параметры AmneziaWG 3.x, включая `HeaderProtectionKey`, `RandomTrailers`, `DisableCookies`, и диапазоны таймеров. Скрипты настройки сети не исполняются.
- Имя сервера из `Endpoint` разрешается системным DNS при старте. Имена сайтов, которые приложение передало прокси, разрешаются внутри туннеля через DNS профиля. При смене IP сервера перезапустите прокси.
- Адреса и маршруты действуют внутри [сетевого стека AmneziaWG](https://github.com/amnezia-vpn/amneziawg-go/tree/v3.1.20261221/tun/netstack). Для IPv6 нужен IPv6-адрес интерфейса. Одного `::/0` в `AllowedIPs` недостаточно.
- Прокси принимает подключения только на loopback. Обратиться к нему может любой локальный процесс. Подробный журнал содержит имена хостов, учитывайте это при публикации логов.
- Если соединение через туннель установить нельзя, запрос завершается ошибкой. Утилита не контролирует собственные DNS-запросы приложений, прямые соединения в обход прокси или UDP/QUIC. SOCKS5 не поддерживается.

## Сборка из исходников

Нужен Go 1.25 или новее. Для тестов с детектором гонок нужны инструменты разработчика Apple.

```sh
brew install go
git clone https://github.com/alexeykomissarov/amnezia-proxy.git
cd amnezia-proxy
make test
make build
./amnezia-proxy --help
make install
```

`make install` устанавливает бинарник в `$(brew --prefix)/bin`. Для установки в другой каталог используйте `make install PREFIX="$HOME/.local"` и добавьте `~/.local/bin` в `PATH`. Установка не меняет профили и настройки.

Тесты работают локально с временными ключами. Они проверяют чтение конфигурации, HTTP POST, передачу буферизованных данных в CONNECT и отказ при недоступном узле. Уведомления о сторонних компонентах приведены в [THIRD_PARTY_NOTICES.txt](THIRD_PARTY_NOTICES.txt).
