# Транспорты сетевого ядра

## Переход на sing-box v1.14.11

26 декабря 2026 года. База выпуска — [SagerNet v1.14.11](https://github.com/SagerNet/sing-box/tree/dd41fd809165ededc39f55d8017713cc7a223b30). Реестры в `include/`, типы в `option/` и стандартные теги между 1.14.10 и 1.14.11 не менялись. Сохранили полный набор транспортов, отдельный профиль `with_turn`, локальный WireGuard с AmneziaWG и Go 1.26.12. Из стабильного тега взяли семь обновлений модулей SagerNet, включая исправления в sing-mux, sing-quic и sing-vmess.

### Совместимость

- [Клиент WebSocket](https://github.com/SagerNet/sing-box/commit/9ec0aff352428d9bf89f952a1934ab1e3910b4c6) при отсутствии явного Host использует имя из TLS без порта. Если сервер ожидает прежнее значение с портом, укажите его в `transport.headers.Host`. Адрес TCP остаётся прежним. [Локальный тест](../../transport/v2raywebsocket/vpnctl_host_test.go) сверяет Host, SNI и адрес назначения в шести вариантах. Он не измеряет доступность из сети оператора.
- В Android скорректирован порядок запуска WireGuard относительно TUN. Локальный модуль WireGuard проверяет состояние сети перед включением устройства. После регистрации обработчика ядро сверяет состояние ещё раз, чтобы учесть паузу или восстановление сети во время запуска. Реализации `ShellSession` должны предоставить `stderrFD()`. В Windows и macOS правила имён и путей процессов теперь игнорируют регистр. При переносе правил с Linux проверьте возможные совпадения.
- Из [ветки stable](https://github.com/SagerNet/sing-box/tree/404d5d746671e0b4d8e158a7abb7ca402fa4e69c) отдельно перенесены [проверка Origin для WebSocket в API и Clash API](https://github.com/SagerNet/sing-box/commit/94bd31257fd02e0deaff40fa4e911e2008736b51) и [исправление DNS для DERP без имени](https://github.com/SagerNet/sing-box/commit/0c61bcfc0526eb380f2067a4820e8bed58e32b61). Для первого заданы точные границы изменений в трёх файлах. Для второго закреплена библиотека Tailscale `4fb5ace8dccd`. Она участвует в Android AAR. В обычном настольном профиле тег `with_tailscale` выключен. Внешний выход Tailscale работает отдельно.

### Повторное подключение и состав сборок в v1.14.11-vpnctl.2

26 декабря 2026 года. База, реестры и версии модулей остались прежними. Решения по 38 источникам из сравнения ниже действуют и для этого исправления.

- **WireGuard и AmneziaWG.** На стенде с временно занятым UDP-портом после пробуждения процесс продолжал работать, но туннель переставал передавать данные. После ошибки устройство могло остаться выключенным, а заданный порт терялся. Теперь ядро сохраняет номер, учитывает отсутствие IPv4 или IPv6 и повторяет открытие с интервалами 250 мс, 1, 3 и 8 секунд. Пауза сети и остановка отменяют таймер. Если все попытки исчерпаны, ядро снова пробует открыть порт при новом исходящем соединении TCP или создании сеанса UDP. При повторной ошибке такие попытки ограничены одной в пять секунд. Если заданный порт по-прежнему занят другим процессом, ядро проверяет его раз в 30 секунд. Это позволяет возобновить приём данных даже без новых исходящих соединений. После успешного открытия проверки прекращаются. [Проверка восстановления](../../transport/wireguard/bind_retry_test.go) дополняет обмен с [официальным клиентом AmneziaWG](../../scripts/awg_official_interop.py) в отдельном сетевом пространстве Linux.
- **WebSocket.** Когда сервер присылает первый кадр вместе с ответом HTTP 101, клиент сохраняет уже полученные данные и освобождает буфер чтения для следующего соединения. [Тест и замер](../../transport/v2raywebsocket/vpnctl_upgrade_test.go) охватывают целый и частично полученный кадр. Изменение касается выделений памяти. Оно не меняет выбор Host, SNI или маршрута.
- **gRPC.** Релизы для компьютеров и Android используют `v2raygrpclite`. Для дополнительного варианта `with_grpc` [проверяются](../../transport/v2raygrpc/vpnctl_dial_test.go) отмена подключения, срок ожидания второго клиента, сброс при смене интерфейса и передача данных после повторного подключения.
- **Сборка.** [Опубликованная программа](../../.github/workflows/release.yml) использует 17 тегов. Сборка из исходников по [DEFAULT_BUILD_TAGS](../../release/DEFAULT_BUILD_TAGS) добавляет ACME, Cloudflared, OpenVPN, OpenConnect, Tailscale и USB/IP. Доступность отдельных возможностей зависит от платформы. В Android есть отдельные профили для полной библиотеки, подписки и тестов TURN. [Проверка CLI](../../release/check_cli_profile.sh) и [проверка AAR](../../release/check_android_profile.sh) сверяют фактический состав каждого варианта. `with_turnrelay` входит в релиз. Отдельный `with_turn` включают явно.

[Воспроизводимый замер на одном исполнителе](https://github.com/PavelLizunov/sing-box-vpnctl/actions/runs/51956194650/job/160638975903) проводился на Linux/amd64 с Go 1.26.12, `CGO_ENABLED=0`, `-trimpath -buildvcs=false` и `-ldflags '-s -w -checklinkname=0'`. Указан размер исполняемого файла до упаковки. Строки с изменёнными тегами сравниваются с первой строкой.

| Профиль | Размер в байтах | Модулей по `go version -m` |
|---|---:|---:|
| Релиз, 17 тегов | 52 162 722 | 106 |
| Без Soar и CONNECT-UDP | 51 765 410 | 105 |
| Без TurnRelay | 50 516 130 | 95 |
| С отдельным TURN | 52 203 682 | 106 |
| Сборка из исходников, 23 тега | 78 074 018 | 149 |

Узкий профиль без Soar и CONNECT-UDP экономит 397 312 байт. Удаление TurnRelay лишило бы клиентов возможности использовать уже настроенные цепочки. По этим причинам состав релиза сохранён. Результаты проверки соединений зависят от сети и доступности серверов.

В пяти прогонах `BenchmarkWebSocketUpgrade/WithFirstFrame` на том же исполнителе медиана выделенной памяти на операцию снизилась с 5 816 до 1 612 байт, число выделений — с 29 до 27. В контрольном сценарии без первого кадра получилось 1 499 и 1 500 байт, по 24 выделения. Тест выполняет рукопожатие в памяти и не измеряет скорость сети.

### Сравнение источников

В [инвентаре](upstreams.json) записаны проверенные ревизии 38 проектов. Поле release отражает выбор GitHub Latest, а версии зависимостей сборки закреплены в [go.mod](../../go.mod).

- В [1.15.0-beta.6](https://github.com/SagerNet/sing-box/tree/ad93cbc1c4088f025dcc57842f66e76cb8c29085) есть клиент и сервер IKEv2, SSTP и MASQUE CONNECT-IP, а также `tailcat` с DERP. В [testing](https://github.com/SagerNet/sing-box/tree/744473e946427f6558e5c8a8422d51bc171f06a8) добавлен клиент NetBird. Переход на sing-wireguard требует отдельной интеграции наших изменений WireGuard. Эти функции в выпуск не включены.
- [Hiddify Core 6.2.1](https://github.com/hiddify/hiddify-core/tree/0a0d403af1491d57cfbeb03fce04c2a6f22d4728) использует Go 1.27.5 и собственные подмодули. В hiddify-sing-box `c44e968b` есть серверы ShadowQUIC и Juicity, в ray2sing `a051d6a2` преобразование профилей Aether в WireGuard или MASQUE. Приложение `4e1d36f0` использует эту связку. У sing-tun `73f81652` изменено восстановление Linux rp_filter и добавлен внешний Wintun. Проверены также материалы hiddify.com. Целиком переносить эту связку в стабильную сборку не стали.
- [TurnRelay 1.2.0](https://github.com/romanrublev/turnrelay/tree/648a2e7a044d200bd58d284daa31e13816a6371a) изменил работу с учётными данными и выделением соединений. Сохраняем адаптацию `4c3dc7ad` и Pion TURN 5.1.3 до парных испытаний с сервером. Для Pion 5.1.5 требуется отдельная проверка одновременных запросов разрешений.
- В [Mieru 3.41.0](https://github.com/enfein/mieru/tree/adc9a97a613353578f06784b2cd61f3816e4cc69) меняются закрытие UDP и выбор пользователя на сервере. В [sing-trusttunnel 0.3.3](https://github.com/xchacha20-poly1305/sing-trusttunnel/tree/5194eaf042540736944cf1f85193ade15b21f996) меняются обработка UDP и остановка HTTP/2 и HTTP/3. Сохраняем 3.40.0 и 0.3.2. Новые регистрации в других форках и обновления серверов сами по себе не подтверждают совместимость наших профилей.

## Переход на sing-box v1.14.10

23 декабря 2026 года для выпуска выбрали [стабильный тег SagerNet v1.14.10](https://github.com/SagerNet/sing-box/commit/b6687472371b340a3eb800beeba34d899c5df659). Изменения затрагивают в том числе gRPC, WebSocket, DNS и TUN. Сохранили все транспорты предыдущего выпуска. Сборки CLI и Android используют Go 1.26.12 и тег `http2legacy`. В upstream удалены сервисы CCM и OCM. Приложениям с Java-обвязкой libbox нужно реализовать `PlatformInterface.underAppStore()`.

Перед выпуском обновили зависимости до `github.com/go-chi/chi/v5 v5.5.0`, `github.com/pkg/sftp v1.13.13`, `github.com/pion/dtls/v3 v3.1.14` и `golang.org/x/net v0.64.0`. Для новой версии x/net требуется `golang.org/x/crypto v0.60.0`. Для совместимости с AmneziaWG продолжает действовать `replace` на локальный модуль WireGuard. Изменения внешнего wireguard-go автоматически в него не попадают.

При сравнении реестров, тегов и зависимостей учли [ветку разработки](https://github.com/SagerNet/sing-box/commit/cc9605359138bf9ee3e35419292d3f47f40f065e) и отдельно [v1.15.0-beta.4](https://github.com/SagerNet/sing-box/commit/cabe4b2386ce26fac20e9309bc1e59d45e84170d). Пробная сборка 1.15 потребовала дополнительных изменений в Android. Новые протоколы пока не включаем. Для них нужны совместимый сервер и отдельное подтверждение работы на нужной сети.

Сверили [ядро Hiddify](https://github.com/hiddify/hiddify-sing-box/tree/5a7894ca3148a27fc2eab43709dab7c6f13c63e8), [hiddify-core](https://github.com/hiddify/hiddify-core/tree/bb574df75ae6f703420e1748657eecc2e9fff9ce), [приложение](https://github.com/hiddify/hiddify-app/tree/51df8c8fff8b2fc1b7a7d40cf83c8da3a3cc66f5), [ray2sing](https://github.com/hiddify/ray2sing/tree/94ced56ca6fd03a008ef057fdc79233274599fc0) и [sing-tun](https://github.com/hiddify/sing-tun/tree/1a08cf97216caea2d0250b77349354f0705ccae7). Hiddify отдельно заменяет модули WireGuard, Tailscale и sing-trusttunnel. Эти замены в наш форк не переносим. По [списку проектов](upstreams.json) проверили версии и сопоставили изменения серверных реализаций. Обновления TurnRelay 1.1.0, Mieru 3.41.0 и sing-trusttunnel 0.3.3 оставили для отдельной проверки совместимости клиента с сервером.

На одной домашней линии сравнили 1.14.7 и пробные сборки 1.14.10 и 1.15.0-beta.4. В трёх сериях у каждой версии прошли одни и те же 6, 4 и 6 из 24 маршрутов. Во всех сериях работали три входа VLESS gRPC и один VLESS WebSocket. Эти замеры относятся к конкретной сети и времени. Для мобильного оператора данных нет. Проверки совместимости на loopback подтверждают только обмен с тестовым сервером.

В пробной сборке Linux amd64 на Go 1.26.11 отключение Soar и CONNECT-UDP сэкономило 401 408 байт. При этом старые конфигурации с этими транспортами перестали бы загружаться. Сохранили полный профиль и отдельную сборку с `with_turn` по запросу. На Go 1.26.12 обе сборки приняли действующую конфигурацию клиента, 12 пакетов прошли проверку с `-race`.

## Soar, CONNECT-UDP и резервные резолверы DNSTT на sing-box v1.14.7

**Решение от 2 декабря 2026 года.** Совместная реализация проверена на `ce2f2aea` поверх стабильного SagerNet `v1.14.7` (`36c518d8`).

- `with_soar` включает TCP outbound `soar`. Он использует только явно заданные DNS-резолверы, а клиент проверяет подпись авторитативного сервера по ключу Ed25519. Аутентификация односторонняя, клиенты подключаются без учётных данных. Доступ к DNS-серверу регулируется сетевой политикой оператора. Флаги `-allow-ports` и `-allow-private` задают разрешённые назначения исходящих TCP-соединений сервера. [Раздел Soar](#soar) · [Руководство Soar](soar.md)
- `with_connectudp` включает UDP outbound `connect-udp` через HTTP/3 Extended CONNECT (RFC 9298). CONNECT-IP (RFC 9484) ждёт подходящего стабильного релиза upstream. [Конфигурация CONNECT-UDP и решение по CONNECT-IP](#connect-udp)
- `fallback_resolvers` доступно в штатной сборке DNSTT. Клиент сначала пробует основной UDP-резолвер, затем явно заданные резервные по порядку. Конфиги без этого поля сохраняют прежнее поведение с одним резолвером. [Руководство DNSTT](dnstt.md)

**Решение от 2 декабря 2026 года.** Оба тега включены в штатные профили поставки `v1.14.7-vpnctl.1`: Linux, Windows, macOS и обе Android AAR. Пользовательская сборка может опустить любой тег и получит заглушку с подсказкой о нём. [Профили CLI и Android](build.md#build-tags) · [Релизный workflow](../../.github/workflows/release.yml)

Для Android доступен отдельный профиль подписок. В нём есть TurnRelay, Mieru, TrustTunnel, XHTTP, AmneziaWG и остальные штатные возможности сборщика Android. vpnctl не выдаёт Soar и CONNECT-UDP в таких подписках, поэтому профиль исключает эти outbounds. Для существующих конфигов JSON с `soar` или `connect-udp` нужны полные релизные AAR. Выбор профиля связан с совместимостью конфигураций и не зависит от сканирования Google. CI проверяет теги в `libbox.so` для API 24 и 21 на arm64. [Сборка и проверка профиля](build.md#opt-in-android-subscription-profile)

```bash
TAGS="$(sed -n 's/^  DEFAULT_TAGS: "\([^"]*\)"$/\1/p' .github/workflows/release.yml)"
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -buildvcs=false \
  -tags "$TAGS" -ldflags '-s -w -checklinkname=0' \
  -o sing-box ./cmd/sing-box
```

В замере владельца на `ce2f2aea` все три stripped-бинарника Linux/amd64 собраны Go 1.26.11 с `CGO_ENABLED=0` и одинаковыми флагами компиляции и линковки. Единственная добавленная зависимость, `github.com/getlantern/soar v0.2.6`, линкуется в сборке с `with_soar`. Замер выполнен до включения тегов в профиль; нижняя строка таблицы и есть профиль `v1.14.7-vpnctl.1`.

| Профиль | Размер, байт |
|---|---:|
| Форк на v1.14.5, штатные теги | 51 437 730 |
| `ce2f2aea`, штатные теги | 51 511 458 |
| `ce2f2aea`, штатные теги + `with_soar,with_connectudp` (профиль `v1.14.7-vpnctl.1`) | 51 912 866 |

В пяти повторах на изолированном loopback передавали по 512 КиБ TCP и 256 UDP-эхо по 1 КиБ. Медианы пикового RSS и CPU-времени процесса sing-box в одной opt-in сборке `ce2f2aea` составили 49 088 КиБ и 0,02 CPU-с напрямую, 58 680 КиБ и 0,16 CPU-с через Soar и CONNECT-UDP. У базы v1.14.5 напрямую — 49 584 КиБ и 0,01 CPU-с. Отдельный IPv6-only прогон с `::1` у клиентов, серверов и целей вернул 65 536 байт по TCP и три UDP-эхо.

- В изолированном сетевом пространстве имён эталонный `soar-server` вернул 65 536 байт по TCP параллельно с тремя UDP эхо-обменами через `masque-go` в том же процессе CLI. Отдельный прогон только CONNECT-UDP зафиксировал ноль DNS-пакетов на портах 53 и 853.
- С эталонным сервером DNSTT проверены переход на резервный резолвер при молчащем основном и повторное подключение. Эхо-обмены через Linux CLI для armv7 и arm64 прошли в QEMU.
- На Windows amd64 сборка `1.14.7-vpnctl.dev+ce2f2aea` прошла `sing-box check` для восьми профилей и согласование SOCKS5 на loopback. Нативно прошли все 24 теста и 39 подтестов CONNECT-UDP, Soar и DNSTT. С эталонным `dnstt-server.exe` проверили SSH через DNSTT. Подтест переключения при недоступном основном резолвере на старте занял 5,06 с, а при потере уже установленного пути — 35,06 с. [Сценарии DNSTT](../../protocol/dnstt/outbound_test.go)
- Собраны семь десктопных целей (Linux amd64, arm64 и armv7, Windows amd64 и arm64, macOS amd64 и arm64). В обеих Android AAR (API 24 и 21) проверены четыре ABI и наличие обоих опциональных тегов. Проверка Android ограничилась артефактами сборки.

Доступность на линии целевого провайдера остаётся неизвестной. Результаты выше получены на изолированном стенде и при проверке сборок.

## Предыдущие итерации

**Решение от 25 ноября 2026 года.** В первой итерации добавлен опциональный UDP outbound `turn` для TURN-сервера с проверяемым TLS и выданными оператором учётными данными. Он подходит как detour для штатного WireGuard endpoint. Включение занимает один build tag. Эффективность на конкретном белом списке зависит от доступности адреса этого реле. Полевых измерений на линии российского абонента с активным ограничением в этом исследовании нет.

- Формат конфига, сервер, сборка, диагностика и отключение описаны в [руководстве TURN](turn.md).
- Во второй итерации в ядро добавлен тип `turnrelay` для статического реле и собственного выхода. [Конфигурация и парная проверка VLESS](turnrelay.md) · [Скорость, YouTube, настройки и передача работы](turnrelay-session-2026-11-26.md).
- Релизные профили Linux, Windows, macOS и Android включают `with_turnrelay`. В форке по умолчанию используются две аллокации (`connections` от 1 до 60). При смене интерфейса и при пропаже аутентифицированного трафика клиент создаёт новую сессию, в том числе после неудачного холодного старта. Исправления сервера и команда сборки по закреплённой ревизии приведены в [руководстве TurnRelay](turnrelay.md).
- В третьей итерации добавлен опциональный inbound и outbound `mieru` за тегом `with_mieru` на библиотеке `enfein/mieru/v3@v3.40.0`. Проверка ограничена loopback-взаимодействием и сборкой; измерений на реальной линии нет. [Раздел Mieru](#mieru).
- Происхождение функций Hiddify, Router Mode, встроенных и внешних протоколов разобрано в [матрице Hiddify](hiddify.md).
- Вторые форки sing-box, звонки, редакторы, DNS, облачные функции и хранилища сопоставлены в [матрице альтернативных проектов](transport-projects.md).
- В [карте управления](transport-management.md) зафиксированы версии всех трёх компонентов, генерация конфигов и подписок, здоровье соединений, DNS, селекторы, статистика и условия продуктовой интеграции.

## Что уже содержит ядро

Граница форка — стабильный тег SagerNet `v1.14.10` (`b6687472`). Ядро содержит AmneziaWG в endpoint WireGuard, XHTTP, DNSTT для потока через фиксированный TCP backend, привязку пользователя к Clash-соединениям и лимиты полосы. Профиль поставки с TrustTunnel и Mieru описан в [разделе о v1.14.5](#переход-на-sing-box-v1145). [База форка](../../release/FORK_UPSTREAM_BASE)

Релиз собирается на Go 1.26.12. Профиль десктопных бинарников хранится в `DEFAULT_TAGS` release workflow. Набор тегов Makefile отличается. Android собирает две AAR c gomobile и NDK. PR CI проверяет границу форка, embedded WireGuard, AWG, DNSTT, регрессии и конфиг. Verify расширяет проверки на системы и архитектуры, mobile и уязвимости. Релизный workflow выпускает контрольные суммы и attestations для точного тега. [Сборка](build.md) · [Граница форка](../../release/FORK_OWNED) · [CI](../../.github/workflows/ci.yml) · [Verify](../../.github/workflows/verify.yml) · [Release](../../.github/workflows/release.yml)

## Переход на sing-box v1.14.7

**1 декабря 2026 года.** В `d2276731` влит стабильный тег `v1.14.7` (`36c518d8`). Изменения затрагивают существующие транспорты, DNS и TUN. Состав реестра и релизные теги на момент слияния совпадали с предыдущей ревизией форка. Пин sing-tun обновлён до `dcdf1d3ba7de`. [Сравнение стабильных тегов](https://github.com/SagerNet/sing-box/compare/a6844a780ba173e189a018d0ac62df67cd50b8e9...36c518d82febfc36a2ce65ab5557ab14948e9afa)

- На Linux прошла кросс-компиляция семи десктопных целей (Linux amd64, arm64 и armv7, Windows amd64 и arm64, macOS amd64 и arm64). Проверены пять прежних конфигурационных профилей. В изолированном прогоне с контролируемым TLS выполнились тесты 32 Go-пакетов, отдельно прошли девять пакетов с `-race`.
- В захвате Linux TUN на внешнем интерфейсе было ноль открытых пакетов к контрольным адресам при работающем и при отключённом реле, по шесть попыток в каждом режиме. В тесте с публичным TLS один раз возник `EOF` на рукопожатии. Три повторных сетевых прогона прошли на обеих ревизиях (`fc071a21` и `d2276731`).
- Размер stripped-бинарника Linux вырос с 51 437 730 до 51 486 882 байт (+49 152). Обе сборки использовали Go 1.26.11 и одинаковые build tags.

### Срез upstream на 2 декабря 2026 года

Сверили отчёт и refs по 38 проектам от 1 декабря. Ниже приведены изменения, проверенные по исходникам на фиксированных ревизиях. Для остальных проектов, включая `hiddify.com` на `34ea67ef`, охват ограничен refs и доступными метаданными релизов. Проверка исходников не измеряет достижимость транспорта на целевой линии. [Инвентарь](upstreams.json)

- **SagerNet.** Актуальный стабильный релиз `v1.14.7` совпадает со `stable` на `36c518d8`. После прежнего среза `593b9b2e` добавлены EDNS0 TCP keepalive, обработка зависших переиспользуемых DNS-соединений и исправления Linux auto-redirect. Реестр и файлы `include/` совпадают с `v1.14.5`. Предварительный релиз `v1.15.0-alpha.16` совпадает с `testing` на `21ce047e`. По сравнению с `fb93a6f4` реестр, `include/quic.go` и сервер MASQUE совпадают побайтно. В сравнении со стабильной веткой у testing есть Tailcat под `with_tailscale` и endpoint’ы `masque-client` и `masque-server` для CONNECT-IP. HTTP/3 сервер использует QUIC-сборку и TLS. В testing обновлены пины sing-tun до `f1dd9d4d8bb9`, sing-quic до `fc401f541d5e` и quic-go до `65dfae751cb1`. Оставляем `v1.14.7` с уже принятым HTTP/3 CONNECT-UDP. Полный CONNECT-IP потребует слоя устройств и TUN из 1.15. [Сравнение stable](https://github.com/SagerNet/sing-box/compare/593b9b2e6b566befd13c9bdcf343b528fd5cab06...36c518d82febfc36a2ce65ab5557ab14948e9afa) · [Реестр stable](https://github.com/SagerNet/sing-box/blob/36c518d82febfc36a2ce65ab5557ab14948e9afa/include/registry.go) · [Реестр testing](https://github.com/SagerNet/sing-box/blob/21ce047e1941eddc15f3bb99e77f99f3163a1f05/include/registry.go) · [Типы MASQUE](https://github.com/SagerNet/sing-box/blob/21ce047e1941eddc15f3bb99e77f99f3163a1f05/protocol/masque/endpoint.go) · [Сервер](https://github.com/SagerNet/sing-box/blob/21ce047e1941eddc15f3bb99e77f99f3163a1f05/protocol/masque/server.go) · [Пины testing](https://github.com/SagerNet/sing-box/blob/21ce047e1941eddc15f3bb99e77f99f3163a1f05/go.mod)
- **Hiddify.** В `v5` engine `b11238d2` исправляет `consistent-hashing` у существующего outbound `balancer`. Значение по умолчанию `max_retry=3` включает поиск по хешу домена, а FNV-1a сохраняет выбор при пересоздании группы с теми же участниками. Добавлены тесты распределения и отказа участника. Реестр, build tags и пины прежние. В core `b5a0e200` уровень `panic` из app теперь отображается в `fatal`. Router Mode, локальные `replace` и gitlinks core прежние. App `66c17f83`, ray2sing `a722bf1b` и sing-tun `fe80f091` совпадают с прежними refs. Выборочно проверены парсер профилей app, преобразователь MASQUE и Linux redirect. Оба релиза core и app по-прежнему `v5.9.15`. Правки обслуживают существующие функции Hiddify. В форк их не переносим. [Изменения engine](https://github.com/hiddify/hiddify-sing-box/compare/4891a0c68ef27353dfaab3a35832239e60176e7f...b11238d229fec1044638129e5bfb6d21ee81a46c) · [Реестр engine](https://github.com/hiddify/hiddify-sing-box/blob/b11238d229fec1044638129e5bfb6d21ee81a46c/include/registry.go) · [Изменения core](https://github.com/hiddify/hiddify-core/compare/4e5a9a357003d0a995360586702fd24c53042e3f...b5a0e200a2d7ce1b860b566d88139f898decb0b7) · [Пины core](https://github.com/hiddify/hiddify-core/blob/b5a0e200a2d7ce1b860b566d88139f898decb0b7/go.mod) · [App](https://github.com/hiddify/hiddify-app/blob/66c17f83a55233ef4a1c80a4606df811227cc210/lib/features/profile/data/profile_parser.dart) · [Ray2sing](https://github.com/hiddify/ray2sing/blob/a722bf1b184d7fcf10248dee45fc099d62646ca8/ray2sing/masque.go) · [Sing-tun Hiddify](https://github.com/hiddify/sing-tun/blob/fe80f0918269863a13628e53e4557b038882504f/redirect_linux.go)
- **Soar.** Указанный в отчёте `117cf10` на девять коммитов старше актуального релиза `v0.2.6` (`2a113bf2`). В релизе поздний ответ на hello даёт клиенту оценку RTT. Discovery даёт медленному резолверу время ответить, прежде чем исключить его. Исправление обработки позднего hello уже есть в закреплённой библиотеке, discovery в нашем адаптере выключен. Сервер и `go.mod` между этими ревизиями совпадают. Текущий `main` на `8e947a77` добавляет к релизу только документацию и файлы развёртывания. Оставляем `v0.2.6`. [От ревизии отчёта до релиза](https://github.com/getlantern/soar/compare/117cf10ba325e31d7e836a47f81e5c6e44f7da21...2a113bf20907a305c6bfb4b0f49141a88a10b5ce) · [От релиза до main](https://github.com/getlantern/soar/compare/2a113bf20907a305c6bfb4b0f49141a88a10b5ce...8e947a7733796954418fbc0027d6f81ea8ec71fb)
- **Mieru.** `v3.40.0` (`9812207b`) остаётся последним релизом. Два коммита до `15040387` меняют закрытие сессии поверх UDP. Сессия дожидается подтверждения отправленных данных с ограниченным ожиданием, а получатель даёт опоздавшим сегментам время прийти. `HashPassword` теперь использует свой буфер. API сервера `apis/server` и `go.mod` прежние. Оставляем релизный пин. При обновлении проверим закрытие под потерями на обеих сторонах. [Изменения Mieru](https://github.com/enfein/mieru/compare/9812207bb8aefc3dd4dcc6a5ce268bf5e28b6c54...1504038739fb09f5fcd538e7387a512270ff59d1) · [API сервера](https://github.com/enfein/mieru/blob/1504038739fb09f5fcd538e7387a512270ff59d1/apis/server/server.go)
- **TrustTunnel.** Стабильный Rust-сервер `v1.3.1` (`113cdc89`) и `v1.3.2-rc.1` (`3c3753c9`, также HEAD) подтверждены по тегам. RC добавляет отдельный TLS-хост для подписки и атомарное перечитывание его настроек вместе с TLS-хостами. У Go-библиотеки стабильный `v0.3.2`, предварительный `v0.4.0-beta.1` (`27f689c5`) и HEAD `c9ea50ba`. Проверили изменение HTTP/2-клиента, закрытие неактивных соединений, health check и остановку HTTP/2 и HTTP/3 сервера. HEAD также поднимает quic-go до `v0.66.0-sing-box-mod.1`. Оставляем `v0.3.2`. Обновление требует парной проверки клиента с официальным Rust-сервером и проверки QUIC-пинов. [Изменения Rust-сервера](https://github.com/TrustTunnel/TrustTunnel/compare/113cdc89559b9d2698e1477b3d0af89e95c0b7cf...3c3753c9dfeddc4d1522e22dffc228dd1c4f948c) · [Изменения Go-библиотеки до beta](https://github.com/xchacha20-poly1305/sing-trusttunnel/compare/c480a82452e27684fc5d0aa320bf849ce98e1ff4...27f689c5105a7f20bc64d5865c49f481cb8ca68c) · [go.mod HEAD](https://github.com/xchacha20-poly1305/sing-trusttunnel/blob/c9ea50baaec1e6260332c434f628b1c848de534b/go.mod)
- **Другие изменения.** В SagerNet sing-tun `f1dd9d4d` есть Go-стек по умолчанию и расширения auto-redirect и DNS. Оставляем стабильный пин `dcdf1d3b` до проверки в составе 1.15. В Psiphon `7d4cf9f8` проверили выбор ECDSA-сертификата для серверных QUIC/TLS с сохранением RSA для gQUIC. В Xray `919d0ae8` проверили разбор датаграмм XDNS и новые каналы XMC. Обе правки относятся к своим протоколам. В OLCRTC `068c5952` изменены только README, во Flashlight `b0124e64` только списки IP. Из этих проектов в инкремент ничего не берём. [Sing-tun](https://github.com/SagerNet/sing-tun/compare/dcdf1d3ba7de167b5d78304c9311521e94228197...f1dd9d4d8bb9b62ab9134ba0d71b220c87af20c3) · [Psiphon](https://github.com/Psiphon-Labs/psiphon-tunnel-core/compare/9544cec63f8d7d1d5a8d284eebd2ebeb560df75f...7d4cf9f869a32e0bb1d320f0f39e509c98476021) · [Xray](https://github.com/XTLS/Xray-core/compare/4d0bfb4d0d543f9efa4efcc5301d715c5c6ec768...919d0ae8eb54b1f4728ce68bef629840b570bb6b) · [OLCRTC](https://github.com/ghostlane-project/olcrtc/compare/2a5153529b0496fe8b42929c56f8cb2e7d36c917...068c59528961193fa2fc476e7c19601337713236) · [Flashlight](https://github.com/getlantern/flashlight/compare/70d2707680a1e66d28bd59df412a75e51a4c9247...b0124e6474120ce96464b0d7c77ec8589d84c538)
- **sing-box-extended и Ghostlane.** Для этих двух проектов сравнили полные деревья Git по путям, режимам файлов и идентификаторам объектов. В sing-box-extended между `d9442d14` и `ec8956ae` изменились 352 пути. Реестр `include/` прежний. Blink добавлен как провайдер существующего транспорта `call`. Bond сбрасывает неполный входящий кадр при ошибке чтения одного из каналов. Это исправление стоит учесть при испытаниях Bond с потерей канала. В Ghostlane между `6becdcdc` и `8ba9366f` изменились 1 252 пути. На месте прежнего Go-модуля Linux CLI теперь Cargo workspace с отдельным компонентом генерации конфигурации ядра. Для текущей интеграции сохраняем штатные реестры sing-box. [Провайдеры call](https://github.com/shtorm-7/sing-box-extended/blob/ec8956ae07d2c0103b19d56b02f0c798e802a68b/transport/call/config.go) · [Чтение кадра Bond](https://github.com/shtorm-7/sing-box-extended/blob/ec8956ae07d2c0103b19d56b02f0c798e802a68b/protocol/bond/conn.go) · [Состав CLI Ghostlane](https://github.com/ghostlane-project/ghostlane/blob/8ba9366fbba2b3ded7a86f792bd2869b6b81c41d/cli/Cargo.toml) · [Генератор конфигураций](https://github.com/ghostlane-project/ghostlane/blob/8ba9366fbba2b3ded7a86f792bd2869b6b81c41d/cli/crates/gl-coreconfig/Cargo.toml)

## Обновление безопасности от 27 ноября 2026 года

Зависимость `github.com/go-chi/chi/v5` обновлена с `v5.3.0` до `v5.4.0` для устранения подмены IP-адреса клиента. `govulncheck` v1.10.0 сообщил `No vulnerabilities found.` для исходников CLI с релизными тегами и для готовых бинарников Linux/amd64 и Windows/amd64. [CVE-2026-114437 / GHSA-j6qf-3m9c-vwj3](https://github.com/advisories/GHSA-j6qf-3m9c-vwj3)

Релизные профили CLI, включая профили Makefile, и обе Android AAR исключают outbound NaiveProxy и его нативную зависимость Cronet. Это устраняет поставку Cronet в рамках задачи [#17](https://github.com/PavelLizunov/sing-box-vpnctl/issues/17), открытой в связи с [CVE-2026-76029](https://nvd.nist.gov/vuln/detail/CVE-2026-76029). При загрузке существующего конфига с outbound `naive` ядро завершает проверку и запуск ошибкой `naive outbound is not included in this build`. В метаданных релизных бинарников Linux/amd64 и Windows/amd64 есть chi `v5.4.0` и `with_turnrelay`, ссылок на `cronet-go` и `with_naive_outbound` нет.

Размер stripped-бинарника Linux/amd64 уменьшился с 50 319 625 до 49 885 346 байт (−434 279 байт). При одинаковом chi `v5.4.0` разница от удаления тегов NaiveProxy и Cronet составила 442 471 байт. Все три сборки использовали Go 1.26.11, `CGO_ENABLED=0`, `-trimpath`, `-buildvcs=false` и одинаковые флаги линковки.

## Переход на sing-box v1.14.5

При выборе `v1.14.5` ветка `stable` была проверена на `593b9b2e`. Пять коммитов после тега меняли tfo-go, настройки Go и тестов, снимки heap и ширину типа записи kTLS. [Сравнение с тогдашней stable](https://github.com/SagerNet/sing-box/compare/a6844a780ba173e189a018d0ac62df67cd50b8e9...593b9b2e6b566befd13c9bdcf343b528fd5cab06)

База форка обновлена до тега `v1.14.5` (`a6844a78`). OpenVPN, OpenConnect и Cloudflare Tunnel остаются за upstream-тегами `with_openvpn`, `with_openconnect` и `with_cloudflared`. В ветке разработки на `fb93a6f4` зарегистрирован endpoint MASQUE со стороной сервера в `protocol/masque/server.go`. В выбранном стабильном теге этой регистрации ещё нет. Релизные профили `v1.14.5-vpnctl.1` для Linux, Windows, macOS и обеих Android AAR включают `with_turnrelay`, `with_trusttunnel` и `with_mieru`. Пользовательские сборки управляют этими транспортами отдельными тегами. [Стабильный реестр](https://github.com/SagerNet/sing-box/blob/a6844a780ba173e189a018d0ac62df67cd50b8e9/include/registry.go) · [Реестр разработки](https://github.com/SagerNet/sing-box/blob/fb93a6f49d2357abd3290e518a477c944a2ff827/include/registry.go) · [Сервер MASQUE](https://github.com/SagerNet/sing-box/blob/fb93a6f49d2357abd3290e518a477c944a2ff827/protocol/masque/server.go)

При переходе на v1.14.5 сверка 38 репозиториев подтвердила ревизии из обзора Hiddify. В реестре Hiddify присутствовали оба направления Mieru и TrustTunnel, в `go.mod` core были закреплены Mieru `v3.38.2` и sing-trusttunnel `v0.3.2`. В форке оставили Mieru `v3.40.0` и sing-trusttunnel `v0.3.2`. Для sing-tun приняли пин `adc31e26d330` из стабильного тега. Тогда же отметили изменения redirect и NAT на `1a13df1a`, сетевых идентификаторов Psiphon на `9544cec6`, Hysteria/SS2022 у Xray на `4d0bfb4d` и изменения настроек, подписок и TLS в TrustTunnel `v1.3.2-rc.1`. Go-библиотека на `c9ea50ba` была на 19 коммитов новее пина, включая обновление зависимостей и тесты ссылок. [Обзор Hiddify](hiddify.md#3-pinned-revisions) · [Исторический реестр](https://github.com/hiddify/hiddify-sing-box/blob/4891a0c68ef27353dfaab3a35832239e60176e7f/include/registry.go) · [Исторические пины](https://github.com/hiddify/hiddify-core/blob/4e5a9a357003d0a995360586702fd24c53042e3f/go.mod)

В форке сохранены chi `v5.4.0` и `x/crypto v0.59.0`. Новое соединение WireGuard использует upstream `ListenPacket` и атомарный указатель, а локальные изменения для reserved-байтов AWG сохранены. Опциональный TURN перенесён на `tls.ClientOptions`. Тесты TURN и WireGuard через TURN с `-race` прошли. Для вложенного wireguard-go сохранён локальный vendor со своими изменениями. Upstream-патч сохранения порта при неподдерживаемом семействе адресов в этом vendor пока отсутствует. [Патч upstream](https://github.com/SagerNet/wireguard-go/commit/afd160a056dc45a17d04fad4c4647fa7144f00c5) Сборка Linux/amd64 с новыми релизными тегами отклоняет outbound NaiveProxy и исключает Cronet из метаданных. Проверены также заглушки без тегов TrustTunnel и Mieru. Тесты TrustTunnel по HTTP/2 и HTTP/3 и Mieru по TCP и UDP проверяют loopback. Замеров на внешней сети для этой ревизии нет.

## CONNECT-UDP

**Решение от 1 декабря 2026 года.** UDP outbound `connect-udp` реализует RFC 9298 через HTTP/3 Extended CONNECT. Он использует стандартный путь `/.well-known/masque/udp/{target_host}/{target_port}/`, HTTP Datagrams с Context ID 0 и DATAGRAM capsules, когда прокси не согласовал QUIC DATAGRAM. Из SagerNet `v1.15.0-alpha.16` взяты формирование пути и обработка датаграмм. Extended CONNECT и кодек капсул предоставляют уже закреплённые `sagernet/quic-go` и `sing-quic`. HTTP/3 выбран из-за публичного API потоков на обеих версиях Go. В HTTP/2 обёртка `x/net/http2` на Go 1.27 передаёт запрос в `net/http`, где публичный `ClientConn` отклоняет `:protocol`. Реализация 1.15 для этого случая использует `go:linkname`. [RFC 9298](https://www.rfc-editor.org/rfc/rfc9298) · [Формирование пути upstream](https://github.com/SagerNet/sing-box/blob/21ce047e1941eddc15f3bb99e77f99f3163a1f05/transport/http/connect_udp.go) · [Капсулы upstream](https://github.com/SagerNet/sing-box/blob/21ce047e1941eddc15f3bb99e77f99f3163a1f05/transport/http/capsule.go) · [HTTP/2 в Go 1.27](https://github.com/SagerNet/sing-box/blob/21ce047e1941eddc15f3bb99e77f99f3163a1f05/transport/http/client_h2_wrap.go)

Тег `with_connectudp` входит в релизный набор с `v1.14.7-vpnctl.1`. Сборка без тега отклоняет конфигурацию этого outbound с подсказкой о теге. Пример для операторского прокси с собственным УЦ:

```json
{
  "type": "connect-udp",
  "tag": "udp-proxy",
  "server": "192.0.2.10",
  "server_port": 443,
  "username": "operator-user",
  "password": "replace-me",
  "tls": {
    "enabled": true,
    "server_name": "proxy.example.net",
    "certificate_path": "/etc/sing-box/proxy-ca.pem"
  }
}
```

TLS 1.3 проверяет цепочку и имя. `tls.server_name` задаёт имя сертификата и HTTP authority. Если это поле опущено, используется `server`. Для частного УЦ укажите PEM в `certificate` или `certificate_path`. Прокси получает `Proxy-Authorization: Basic …`. Штатный dialer применяет `detour` и остальные параметры подключения ядра. Для имени прокси обязателен явный `domain_resolver`. Домен UDP-назначения передаётся прокси в URI. При использовании этого DNS-пути сохраняйте доменное назначение в правилах маршрутизации.

Одна UDP-ассоциация обслуживает один адрес назначения и открывает собственное QUIC-соединение. Закрытие outbound и смена интерфейса отменяют открытие и разрывают текущие ассоциации. Размер нативной датаграммы ограничен PMTU QUIC, а срок записи для неё недоступен в текущем QUIC API. Поддерживается стандартный шаблон URI и только HTTP/3.

Проверка на loopback с Go 1.26.11 покрыла UDP в обоих режимах, пустую датаграмму, IPv6 в URI, Basic и отказ 407, неверное имя и недоверенный сертификат, а также reset во время запроса и после открытия. В отдельном пространстве имён CLI передал UDP через независимый сервер `masque-go v0.6.0`. Прокси разрешил тестовое имя назначения через локальное соответствие, а ядро разрешило имя прокси через `hosts`. Захват на портах 53 и 853 был пуст. Проверка конфигурации прошла с тегом и завершилась ожидаемой ошибкой в релизном бинарнике без тега. Измерений на реальной линии нет. [Тесты](../../protocol/connectudp/outbound_test.go) · [Сервер masque-go](https://github.com/quic-go/masque-go/tree/c1cf0e4dd6439aea94d5491b27439a4736f00246)

**CONNECT-IP (RFC 9484).** Перенос охватывает 14 файлов в `protocol/masque`, `transport/masque` и `transport/device`, а также общий HTTP-транспорт и интеграцию с маршрутизатором. Upstream endpoint управляет назначенными IP-адресами и маршрутами, проверяет маршруты и TTL/Hop Limit, обрабатывает ICMP/PMTU и подключает `transport/device` к TUN, системному стеку и NAT. В 1.14.x этого слоя `transport/device` нет, а upstream MASQUE использует более новые `sing-tun` и QUIC. Перенос только HTTP-сессии оставит непокрытыми фильтрацию пакетов, обратный путь и обновление адресов и маршрутов. Полноценный endpoint целесообразно принимать вместе с upstream 1.15 и проверять на поддерживаемых TUN-платформах. [RFC 9484](https://www.rfc-editor.org/rfc/rfc9484) · [Endpoint upstream](https://github.com/SagerNet/sing-box/tree/21ce047e1941eddc15f3bb99e77f99f3163a1f05/protocol/masque) · [Слой устройства](https://github.com/SagerNet/sing-box/tree/21ce047e1941eddc15f3bb99e77f99f3163a1f05/transport/device) · [Пины upstream](https://github.com/SagerNet/sing-box/blob/21ce047e1941eddc15f3bb99e77f99f3163a1f05/go.mod)

## TrustTunnel

**Решение от 27 ноября 2026 года.** В форк добавлены inbound и outbound `trusttunnel` за тегом `with_trusttunnel`. Тег включён в профили поставки `v1.14.5-vpnctl.1`. В пользовательской сборке без тега проверка конфигурации обоих направлений подсказывает, с каким тегом перекомпилировать ядро. Библиотека закреплена на `sing-trusttunnel v0.3.2` (`c480a82452e27684fc5d0aa320bf849ce98e1ff4`, GPL-3.0-or-later). Спецификация протокола распространяется на условиях Apache-2.0. [Go-библиотека](https://github.com/xchacha20-poly1305/sing-trusttunnel/tree/c480a82452e27684fc5d0aa320bf849ce98e1ff4) · [Реализация протокола](https://github.com/TrustTunnel/TrustTunnel) · [Сравнение с Hiddify](hiddify.md#815-trusttunnel)

- Inbound использует `listen`, `listen_port`, `users` и штатную секцию `tls`. HTTP/2 без TLS доступен для TCP. Включение UDP или QUIC требует TLS. При включённом TLS UDP работает по умолчанию. Inbound с `quic: true` принимает HTTP/3 на UDP-порту своего HTTP/2 listener.
- Outbound требует `server`, `server_port`, непустые `username` и `password`, а также `tls.enabled: true`. TLS проверяет сертификат штатными средствами ядра. Клиент использует HTTP/2 по умолчанию, `quic: true` выбирает HTTP/3 и требует сборку с `with_quic`. При QUIC доступен `quic_congestion_control` со значениями `bbr` (по умолчанию), `cubic` и `reno`.
- `udp: false` отключает `_udp2` на соответствующей стороне. Outbound разрешает доменные назначения UDP через DNS-маршрутизатор ядра, поскольку пакетный формат передаёт IP-адрес. Штатный dialer применяет настройки `detour`, DNS, интерфейса и routing mark для подключения к серверу. `health_check: true` выполняет проверку после 7 секунд без новых потоков. При обновлении интерфейса активная сессия закрывается, следующий запрос создаёт новую.
- Inbound использует сервер из закреплённой библиотеки. Outbound управляет CONNECT-потоками через HTTP/2 и HTTP/3 непосредственно, чтобы отменять запросы и закрывать сессию без гонки между `Close` и получением тела ответа в клиенте v0.3.2.

| Linux/amd64, Go 1.26.11 | Размер, байт | `go version -m` | `govulncheck@v1.10.0`, source / binary |
|---|---:|---|---|
| Исходный релизный профиль без TrustTunnel | 50 340 105 | 0 записей `sing-trusttunnel` | 0 / 0 |
| Исходный профиль с `with_trusttunnel` | 50 462 985 | `sing-trusttunnel v0.3.2` | 0 / 0 |

Обе сборки выполнены с `CGO_ENABLED=0 -trimpath -buildvcs=false -ldflags="-s -w -checklinkname=0"`. Прибавка составила 122 880 байт (120 КиБ, 0,24%). Изменение списка runtime-модулей ограничено добавлением `sing-trusttunnel`. Версии QUIC, sing, sing-quic, chi, dhcp, gRPC, `x/crypto` и `x/net` совпали. База Go Vulnerability Database обновлена 24 ноября 2026 года в 15:56 UTC.

Loopback под `-race` подтвердил TCP echo и UDP echo через `_udp2` по HTTP/2 с TLS и по HTTP/3. Проверены отказ при неверных учётных данных или отсутствии TLS в outbound, закрытие активных соединений и восстановление после `InterfaceUpdated`. Отдельная сборка без `with_quic` прошла тест HTTP/2. Полевые измерения, физическое переключение Wi-Fi/LTE и совместимость с официальным Rust-клиентом или сервером в этом проходе не проверялись.

## TurnRelay и стандартный TURN

Сравнение ниже относится к неизменённому модулю автора на момент первой итерации. Затем в этот форк перенесли совместимую с Go 1.26 часть TurnRelay для статического реле и исправили запуск в lifecycle sing-box 1.14.4. Детали переноса, ограничения и полевые измерения вынесены в [отчёт по интеграции](turnrelay.md).

В таблице сведения о регистрации, режиме передачи и зависимостях получены из кода. Замеры этой работы приведены ниже. Оценки зрелости и приоритета относятся к данному форку.

| Параметр | TurnRelay | Pion TURN в этом форке |
|---|---|---|
| Ревизия и активность | тег `v0.7.0-beta` на `06f8b98f`, HEAD `4c3dc7ad` от 10 октября. Есть тесты библиотеки и адаптера под race на Ubuntu. [Исходники][tr] · [CI][trci] | Стабильная линия v5, `v5.1.3`, `f00fda47`, 24 октября. Ветка v6 на момент проверки имела release candidate. [Pion][pion] |
| Механизм и реестр | Вложенный модуль `turnrelay/singbox` экспортирует `RegisterOutbound`, передаёт типизированные опции в штатный реестр. Использует пул аллокаций и дополнительный формат между клиентом и своим сервером. Провайдеры в этом дереве — static и VK. [Реестр][trreg] · [Dialer][trdial] | Небольшой адаптер регистрирует тип `turn` через существующий хук форка. Стандартные STUN/TURN сообщения поверх одного TLS-соединения на аллокацию, без медиапротокола, регистрации на площадке или отдельного клиентского процесса. [Адаптер](../../protocol/turn/outbound.go) · [RFC 8656](https://www.rfc-editor.org/rfc/rfc8656.html) |
| Сеть и сервер | Режим wireguard принимает UDP в сторону фиксированного сервера с совместимым сервером TurnRelay перед WireGuard. В режиме exit библиотека регистрирует TCP и UDP, использует собственный `turnrelay-server`, KCP/smux и общий секрет. Обычный TURN-сервер сам по себе не является этим exit. [Outbound][trout] · [Exit][trexit] | TLS TURN с long-term authentication и правами на разрешённые UDP peers. Отдельный exit не нужен. Доступны UDP и DNS по UDP. TCP/IP через верхний WireGuard требует соответствующего peer. IPv4 и IPv6 возможны при выдаче аллокации нужного семейства. [Интерфейс клиента][pionclient] |
| Совместимость и цена переноса | Адаптер объявляет sing-box 1.14.0 и Go 1.27.0. `go list` под нашим 1.26.11 завершается требованием Go ≥1.27. Корень запрошен как `v0.1.0-beta` с локальным `replace => ../`. Go не переносит этот replace из зависимости; в дереве этого тега ещё нет пакета `exit`. Для отдельного потребителя необходимы согласованные версии обоих модулей. С Go 1.27.3 статическая сборка адаптера в workspace с исходным `fe24739a` и обеими директориями TurnRelay прошла. При добавлении в граф выбранного здесь Pion TURN 5.1.3 сборка старого адаптера останавливается на несовместимых интерфейсах pion/transport/v4 и v5. Поставляемый tray/daemon ядру не требуется. Размер чистой прибавки на релизном toolchain измерить нельзя. Android AAR и наша матрица этим адаптером не проверены. [go.mod][trmod] · [Старое дерево][oldtr] | Go 1.24+ у библиотеки, сборка с нашим Go 1.26.11. MIT, разрешительная лицензия для включения с сохранением уведомлений. Три прямых импорта из модулей Pion — turn/v5, transport/v5 и logging. На Linux в tagged binary на семь записей Dep больше. Сложность поддержки в основном в lifecycle, дедлайнах и тестировании. [go.mod Pion][pionmod] · [Лицензия][pionlic] |
| Зависимости и нагрузка | 14 прямых требований в корневом go.mod, включая Pion DTLS/SRTP/STUN/TURN, sing, KCP, smux, fhttp и tls-client. Общий dialer импортирует код VK и при выборе static. По умолчанию 30 workers. Числа скоростей в RFC проекта отнесены авторами к другому клиенту и пользовательским сообщениям; независимого измерения TurnRelay здесь нет. [Манифест][trroot] · [Происхождение чисел][trperf] | Пул фоновых соединений на старте отсутствует. По одному TCP/TLS-сокету, аллокации и циклу чтения на открытый UDP-сокет. Для удалённого шлюза TCP может усиливать задержку при потерях. Замеры ниже относятся к loopback. |
| Аутентификация, DNS, ошибки | Доступен pin DTLS-сертификата. Без pin DTLS-клиент принимает произвольный сертификат. В режиме exit требуется пароль, в режиме WG личность верхнего peer проверяет WireGuard. При имени реле есть `net.ResolveUDPAddr` до вызова dial hook. Риски платформенного аккаунта и видимость объёма оператору прямо описаны авторами. GPLv3, NOTICE перечисляет происхождение частей. [DTLS][trdtls] · [Сокет][trrelay] · [Модель угроз][trsec] · [NOTICE][trnotice] | Отвергает cleartext, `insecure`, пустые имя/пароль. Сервер проходит штатную TLS-проверку, адрес и detour обрабатывает dialer ядра. Pion получает числовой адрес для уже подключённого потока. Публичность UDP-данных на участке реле → peer зависит от верхнего протокола. Логи не содержат пароль. |
| Восстановление | Адаптер подписывается на смену default interface, вызывает handover пула и unregister при закрытии. Статистика и состояния работников доступны в библиотеке. Это свидетельство механизма в коде; поведение на конкретной сети не измерялось. [Outbound][trout] · [Pool][trpool] | Обрыв TLS пробуждает ожидающий UDP flow, смена интерфейса отменяет setup и закрывает старые аллокации. Следующий flow переподключается. В сквозном тесте верхний WG восстановил путь без рестарта. |
| Решение | Следить за совместимым модульным релизом, обязательной аутентификацией сервера и интеграцией DNS. Предложение SagerNet #4534 открыто. В первоначальном срезе upstream 1.14.4 и testing, а также в дереве и go.mod Hiddify v5 интеграция romanrublev отсутствовала. Hiddify регистрирует собственный тип `call`. [Реестр Hiddify](https://github.com/hiddify/hiddify-sing-box/blob/4891a0c68ef27353dfaab3a35832239e60176e7f/include/h_call.go) [Предложение](https://github.com/SagerNet/sing-box/issues/4534) | Включён для эксперимента через `with_turn`. Проверена передача через собственное реле. Обычный доступ к домену сервиса звонков сам по себе не делает это реле доступным. |

**Как соотносятся Call Tunnel, HydraCore и OLCRTC.** Call Tunnel в shtorm-7 и Hiddify — семейство провайдеров с собственным сервером и bridge. HydraCore собирает изменённый sing-box-extended с форками Pion и своим протоколом. OLCRTC имеет отдельные API ядра и более тяжёлого прикладного клиента; возможности конкретного адаптера ограничивает его pin. Для всех трёх стоимость включает собственный формат и жизненный цикл соединения, проверки аутентификации и поведение внешней службы. Они не являются взаимозаменяемыми backend для стандартного outbound `turn`. Реальные интерфейсы, носители и лицензии перечислены в [сравнении форков](transport-projects.md) и [матрице Hiddify](hiddify.md).

В контрольной программе, которая только создаёт registry и проверяет тип, добавление полного адаптера TurnRelay увеличило stripped Linux/amd64 ELF с 35 840 263 до 43 061 511 байт (+7 221 248). Обе сборки использовали один workspace с исходным `fe24739a`, корнем и адаптером TurnRelay на `4c3dc7ad`, Go 1.27.3, релизными тегами, `CGO_ENABLED=0`, `-trimpath -ldflags="-s -w -checklinkname=0"`. Это прибавка для реестра без точки запуска VPN. Сравнение с полноценным релизом нашего ядра приведено отдельно ниже.

Для следующей проверки Pion заслуживают внимания открытые PR по подготовке UDP peer и поддержке DTLS. Изменения в этих PR не входят в выбранный pin. Закрытый PR Hiddify по синхронизации testing полезен как история переноса, готовность функций проверяется в фактическом реестре ветки. [Pion #585](https://github.com/pion/turn/pull/585) · [Pion #632](https://github.com/pion/turn/pull/632) · [Hiddify #34](https://github.com/hiddify/hiddify-sing-box/pull/34)

## Mieru

**Решение.** Mieru добавлен как inbound и outbound `mieru` за тегом `with_mieru`. Тег включён в профили поставки `v1.14.5-vpnctl.1`. Закреплён `github.com/enfein/mieru/v3@v3.40.0` (GPL-3.0). Адаптер использует официальные API библиотеки `apis/client` и `apis/server`, а не переписанный протокол: регистрация идёт через существующие реестры, исходящие TCP/UDP-соединения — через общий dialer ядра, входящие сокеты — через `ListenOptions`, включая `bind_interface`, `routing_mark`, `netns`, `reuse_addr`, TCP keepalive, `tcp_fast_open` и UDP fragment. Inbound принимает несколько пользователей. Пароли, производные ключи и содержимое трафика в лог не пишутся; в журнал попадают только тег, адрес и имя пользователя.

Конфигурация inbound и outbound:

```json
{
  "inbounds": [{
    "type": "mieru",
    "tag": "mieru-in",
    "listen": "127.0.0.1",
    "listen_port": 18443,
    "transport": "tcp",
    "users": [{"username": "alice", "password": "replace-me"}]
  }],
  "outbounds": [{
    "type": "mieru",
    "tag": "mieru-out",
    "server": "127.0.0.1",
    "server_port": 18443,
    "transport": "tcp",
    "username": "alice",
    "password": "replace-me",
    "multiplexing": "off",
    "handshake_mode": "HANDSHAKE_STANDARD"
  }]
}
```

Вместо `server_port`/`listen_port` можно задать `port_range` (`"8000-9000"`) или список `port_bindings` с полями `port`, `port_range`, `transport`. Смешивать одиночный порт и `port_bindings` нельзя. `transport` принимает `tcp` или `udp`, `multiplexing` — `default`, `off`, `low`, `middle`, `high`, `handshake_mode` — `HANDSHAKE_STANDARD` или `HANDSHAKE_NO_WAIT` (0-RTT). Пароль и имя обязательны на обеих сторонах.

**Свойства протокола.** Mieru не использует TLS и SNI: весь поток шифруется и дополняется, ключ выводится из имени, пароля и текущего двухминутного шага времени. Расхождение часов ломает соединение, а обычный TLS-анализ к такому трафику неприменим. Криптография в библиотеке собственная и не проходила внешний аудит; это ограничение самого проекта, а не адаптера. Официальный сервер `mita` и inbound этого форка — альтернативы, но взаимная проверка с `mita` в этой работе не выполнялась.

**Loopback-проверка.** В [protocol/mieru/mieru_test.go](../../protocol/mieru/mieru_test.go) под `-race` пройдены TCP- и UDP-эхо между outbound и inbound через `127.0.0.1`, отказ при неверном пароле, неверном имени и неизвестном пользователе, повторный цикл `Start`/`Close` без роста числа горутин и проверки ошибок конфигурации. Отдельно проверено, что `sing-box check` принимает конфиг с тегом и завершается явной ошибкой без тега. Это только loopback-взаимодействие адаптеров и сетевого стека хоста. Оно не измеряет доступность в сети с ограничениями, не проверяет DPI, потери, RTT, MTU, мобильную сеть и не заменяет полевой замер. Утверждение о пригодности Mieru на конкретной линии требует отдельного испытания на ней.

**Исторический замер до обновления v1.14.5.** Обе stripped-сборки Linux/amd64 собраны Go 1.27.3 с `CGO_ENABLED=0`, тегами `release/DEFAULT_BUILD_TAGS,with_purego` (без `with_mieru` и с ним) и флагами `-trimpath -buildvcs=false -ldflags="-s -w -checklinkname=0"`. `with_purego` нужен для сборки naive outbound без CGO; он присутствует в обеих сборках. Размер без Mieru — 82 190 599 байт, с Mieru — 83 202 311 байт, прибавка 1 011 712 байт (+1,23%). `go version -m` показывает ноль записей `enfein/mieru` в default-сборке и `github.com/enfein/mieru/v3 v3.40.0` в opt-in. Пин библиотеки не понизил версии: в обеих сборках `x/crypto v0.59.0`, `x/net v0.62.0`, `x/sys v0.50.0`, `chi v5.3.0`, `dhcp c76316d4aa82`, `grpc v1.83.2`, `protobuf v1.36.11`. `govulncheck` в режиме исходников с `with_mieru` и в режиме binary для обоих бинарников сообщил ноль уязвимостей. Профиль поставки v1.14.5 включает Mieru по умолчанию и собирается без `with_purego`.

**Отключение.** В пользовательской сборке убрать тег `with_mieru`. Без тега тип `mieru` остаётся в реестре заглушкой и отклоняет конфиг ошибкой `mieru is not included in this build, rebuild with -tags with_mieru`; код `enfein/mieru` в бинарник не линкуется.

## Soar

**Решение от 1 декабря 2026 года.** В форк добавлен outbound `soar` за тегом `with_soar`, без inbound. Тег включён в профили поставки `v1.14.7-vpnctl.1`. Закреплена неизменённая публичная библиотека [`getlantern/soar`](https://github.com/getlantern/soar) `v0.2.6` (`2a113bf20907a305c6bfb4b0f49141a88a10b5ce`, Apache-2.0). Адаптер использует только официальные типы и методы (`soar.NewClient`, `soar.Config`, `Client.DialContext`, `Client.Close`, `Client.Established`, `Client.PathStats`); копий и форков библиотеки в дереве нет, границы `[derived]` не расширяются. Проверены `SPEC.md` и `testdata/vectors.json` закреплённой ревизии, `cmd/soar-server` и серверная часть `server.go`; HEAD `8e947a77` отличался на три коммита только в `DEPLOY.md`, `README.md` и `deploy/`, Go-код не менялся. [Спецификация](https://github.com/getlantern/soar/blob/2a113bf20907a305c6bfb4b0f49141a88a10b5ce/SPEC.md) · [Лицензия](https://github.com/getlantern/soar/blob/2a113bf20907a305c6bfb4b0f49141a88a10b5ce/LICENSE) · [Инвентарь](upstreams.json)

- Регистрация идёт через существующий хук форка: `registerVPNCTLOutbounds` в `include/dnstt.go` вызывает `registerSoar`. Файлы форка — `include/soar*.go`, `option/soar.go`, `protocol/soar/*`; без тега тип остаётся заглушкой. Бюджет хука `go.mod` поднят на одну строку требования, `go.sum` укладывается в прежний.
- Один клиент, один набор путей и одна сессия на все соединения outbound. В `ce2f2aea` каждый уникальный адрес и порт резолвера получает отдельный UDP-сокет. При первом подключении общий dialer ядра открывает сокеты через `ListenPacket`. TCP-пути к резолверам открываются через `DialContext`. К этим подключениям применяются `detour`, `bind_interface`, `routing_mark` и `netns`. `Close` и `InterfaceUpdated` закрывают клиент и его сокеты. [Маршрутизация запросов туннеля](soar.md#конфигурация)
- Только явные резолверы: `soar.Discovery` всегда выключен, `/etc/resolv.conf` и встроенные списки стран не читаются, резолверы обязаны быть IP-литералами. Ключ сервера обязателен, зона проверяется до первого запроса, значения ключа нет ни в одной ошибке.
- Ограничения: только TCP; `DialContext` возвращает соединение до подтверждения `OPENED`, поэтому недоступное назначение видно как `soar.ErrStreamReset` при первом обмене, а не как ошибка dial; имя назначения разрешает сервер, DNS-политика ядра на него не действует; статистики в Clash API нет; встроенные списки резолверов и диапазонов линкуются в бинарник всегда.
- Проверка на синтетическом стенде без публичного DNS: свой авторитативный сервер `soar.Serve` со своим ключом и зоной, форвардящий резолвер и TCP-эхо на loopback. Под `-race` пройдены обмен, 64 КиБ в обе стороны, чужой ключ сервера, чужая зона, отказ назначения, закрытие и `InterfaceUpdated`, 19 вариантов некорректного конфига. Тесты без тега подтверждают заглушку, тесты с тегом — регистрацию и запуск в `box`.
- В первоначальном замере Soar на Go 1.27.4 размер Linux/amd64 вырос с 50 839 712 до 51 159 200 байт (+319 488, +0,63%). На встроенные списки приходится 90 112 байт. `go version -m` показал одну дополнительную запись модуля, версии `x/crypto v0.59.0` и остальных пинов сохранились. `govulncheck@v1.10.0` в режимах исходников и binary сообщил `No vulnerabilities found.` [Условия первоначального замера](soar.md#размер-и-уязвимости)
- Hiddify на `4891a0c6` имеет собственный адаптер на этой библиотеке, но с `resolvers: "auto"`, discovery, smart-pool с DoT/DoH, предварительным запросом `www.google.com` и форком `hiddify/soar` через `replace`. Из-за требования «только явные резолверы, без форка» этот путь не принят; сравнение и цена решения описаны в [руководстве Soar](soar.md#сравнение-с-hiddify).
- Полевых измерений нет. Loopback подтверждает обмен, отказы и работу адаптера, но не доступность через реальный рекурсивный резолвер, не устойчивость к DPI, не скорость и не задержку. Включение в поставку — решение владельца от 2 декабря 2026 года для `v1.14.7-vpnctl.1`; полевой замер на целевой линии по-прежнему не выполнен.

## Что взять из Hiddify

Router Mode в `hiddify-core` настраивает TUN, auto_redirect, пересылку IP и исключения для ответного трафика. Для шлюза особенно интересны проверки возвратного пути для SSH и port forwarding, локальных адресов и поведения firewall4 на OpenWrt. Эти случаи следует перенести в приёмочные тесты VPNRouter, сохранив единое управление сетью. Лицензии Hiddify core и app содержат дополнительные ограничения. [Реализация Router Mode](https://github.com/hiddify/hiddify-core/blob/4e5a9a357003d0a995360586702fd24c53042e3f/v2/config/router_mode.go) · [Проверенные различия компонентов](hiddify.md#6-non-protocol-improvements)

| Группа | Практическое решение |
|---|---|
| DNSTT, MasterDNS, Soar | В DNSTT добавлен упорядоченный резерв, в Soar используются явные резолверы. Отдельно изучить защищённый bootstrap и сравнить DNS-протоколы на одинаковой делегации и резолвере. Ускорение, заявленное авторами, требует повторения замеров. |
| TrustTunnel, Mieru | В поставке есть оба направления. Следующий шаг — парная проверка с официальными серверами. [TrustTunnel](#trusttunnel) · [Mieru](#mieru) |
| Sudoku | В Hiddify есть адаптер. Отдельно проверить библиотеку, сервер, набор крипторежимов и размер сборки. |
| Psiphon, Bond | Оценить размер и запуск Psiphon для резервного профиля. Для Bond отдельно проверить поведение при выпадении канала, порядок доставки и обратное давление. |
| Call Tunnel, GooseRelay, XDRIVE | Для клиента и собственного сервера существенны формат, идентичность peer, квоты сторонней службы, отказ аккаунта и восстановление. Массовую выдачу через подписки отложить. |
| AmneziaWG | Сравнивать исправления wireguard-go и тесты совместимости с нашим портом. Уже работающий endpoint обслуживает исходный профиль и вариант с TURN detour. |

## Приёмка эксперимента

Тест приёма проходит через независимые процессы coturn 4.18.0 и sing-box и отдельный UDP peer. Передано 500 из 500 измеренных датаграмм по 1200 байт с проверкой адреса реле, данных, TLS-имени, УЦ и long-term authentication. Стенд работал в отдельном network namespace с loopback. Для тестов с Pion проверены IPv4/IPv6, DNS-ответ, короткие датаграммы, отмена настройки, неверный пароль/сертификат, отсутствие запроса системному резолверу для доменного peer, потеря TLS и повторное соединение. [Проверки outbound](../../protocol/turn/outbound_test.go)

Два запущенных sing-box с userspace WireGuard передают TCP, UDP и DNS через реле. При отключении реле проверяется отсутствие UDP-пакета и DNS-запроса на принимающей стороне. После восстановления и после сигнала `Network.ResetNetwork` путь проверяется повторно. Отдельные повторы под race выявили гонку публикации сокета в WireGuard ClientBind; публикация исправлена. Сценарий проверяет выбранный маршрут ядра. Проверка Linux TUN с наблюдением внешнего интерфейса описана ниже. Для смены Wi-Fi/LTE и системных политик других платформ нужны устройства. [Сквозной тест](../../include/turn_wireguard_test.go) · [WireGuard bind](../../transport/wireguard/client_bind.go)

**Linux TUN и утечки.** Клиент и dual-stack UDP/DNS-получатели с coturn работали в двух сетевых пространствах имён, соединённых veth. До включения TUN все шесть контрольных запросов IPv4/IPv6 по TCP, UDP и DNS дошли напрямую. После включения `auto_route`, `strict_route` и явного `hijack-dns` захват показал все шесть попыток на TUN и ноль пакетов к контрольным подсетям на внешнем интерфейсе. Успешные UDP/DNS-ответы пришли с адресов реле, TCP через UDP-only outbound получил отказ. После остановки coturn шесть попыток снова появились на TUN, ноль открытых пакетов — на внешнем интерфейсе. Захват на uplink видел попытки подключения к порту реле, потерь самого захвата не зарегистрировано. Этот тест использует явную DNS-конфигурацию и проверяет конкретные адреса. Настройки системного резолвера NetworkManager и мобильные kill switch остаются отдельными проверками. [Воспроизводимый стенд](../../scripts/turn_tun_probe.py)

**Размер и целевые сборки.** На Linux/amd64 исходный бинарник занимает 48 713 993 байта, кандидат без тега — 48 718 089, с тегом — 49 234 185. Разница между двумя вариантами кандидата — 516 096 байт, от исходной версии до tagged — 520 192 байта (+1,07%). Бинарники собраны с одинаковыми Go 1.26.11, CGO_ENABLED=0, релизными тегами, `-trimpath -buildvcs=false -ldflags="-s -w -checklinkname=0"`.

| Цель | Результат |
|---|---|
| Linux amd64 / arm64 / armv7 | Три исполняемых файла с опциональным outbound собраны, исполнение и регрессии проверены на amd64. |
| Windows amd64 / arm64 | Два PE собраны. |
| macOS amd64 / arm64 | Собраны обе архитектуры Mach-O, из которых релизный CI формирует universal binary. |
| Android API 24 / API 21 | Собраны modern и legacy AAR. Проверены minSdk, CRC, Java-классы и четыре ABI в каждой библиотеке. Go build info всех восьми ELF содержит `with_turn` и `pion/turn/v5`. Физическое устройство не использовалось. |

Полный набор тестов корневого Go-модуля проходил с релизными тегами и `with_turn`. Для netns и raw-socket тестов использовалось пользовательское сетевое пространство имён. Отдельно прошли embedded WireGuard device/conn под race, эталонный DNSTT-сервер с SSH, тесты AWG, XHTTP и ограничения полосы. В штатной CLI сборке пример `turn` завершается ошибкой неизвестного типа, в экспериментальной проходит `sing-box check`.

**Нагрузка клиента.** Linux amd64, Ryzen 9 7945HX3D, Go 1.26.11, `GOMAXPROCS=3`. Один UDP flow через direct inbound. Для каждого режима запущено три новых процесса, порядок режимов чередовался. В каждом процессе 1000 разогревающих и 30 000 последовательных эхо-обменов с полезной нагрузкой 1200 байт. Генератор проверял все байты, номер и источник. Полезная нагрузка и ответы прошли во всех 360 000 измеренных обменах. CPU — разница utime+stime клиента за измеренный интервал; RSS — максимальный наблюдаемый Rss из smaps_rollup, выборка раз в 25 мс. Сервер и генератор работали в других процессах.

| Сборка и маршрут | CPU клиента, секунды, медиана (min–max) | Пик RSS клиента, МиБ, медиана (min–max) |
|---|---:|---:|
| До изменения, direct | 1,30 (1,19–1,76) | 44,17 (42,88–48,10) |
| Кандидат без тега, direct | 1,26 (1,23–1,75) | 43,34 (42,90–48,95) |
| Кандидат с тегом, direct | 1,26 (1,24–1,33) | 49,33 (46,80–49,73) |
| Кандидат с тегом, TURN | 1,68 (1,56–1,72) | 48,68 (46,29–52,01) |

Разброс RSS на занятой машине составляет несколько МиБ. Отдельный Go benchmark измеряет весь loopback-обмен, включая Pion-сервер и echo. За три серии по две секунды медианы для 1200 байт составили 15,2 мкс и 2 аллокации для direct, 52,5 мкс и 49 аллокаций через TURN. Это не прогноз пропускной способности ISP, RTT мобильной сети или нагрузки OpenWrt.

**Проверка зависимостей.** В Linux-бинарнике с релизными тегами — 96 Dep по `go version -m -json`, с TURN — 103. Дополнительно слинкованы pion/{turn/v5,stun/v4,transport/v5,dtls/v3,logging,randutil} и wlynxg/anet. В графе модулей общий pin DTLS поднялся с 3.1.5 до 3.1.9, testify с 1.12.0 до 1.12.1. Сборка без тега сохранила набор и версии слинкованных Dep исходной Linux-сборки. `govulncheck` v1.10.0 в режиме анализа исходников нового пакета сообщил ноль достижимых уязвимостей. Анализ полного ELF до и после нашёл один и тот же набор из пяти записей по символам DHCP, x/crypto и chi. Перед включением TurnRelay в релиз обновлены chi до v5.3.0, DHCP до ревизии c76316d4aa82 и x/crypto до v0.59.0. [GO-2026-6237](https://pkg.go.dev/vuln/GO-2026-6237) · [GO-2026-5932](https://pkg.go.dev/vuln/GO-2026-5932) · [GO-2026-5777](https://pkg.go.dev/vuln/GO-2026-5777) · [GO-2026-5775](https://pkg.go.dev/vuln/GO-2026-5775) · [GO-2026-5774](https://pkg.go.dev/vuln/GO-2026-5774)

## Как обновлять исследование

Workflow **Transport upstream changes** доступен по расписанию раз в неделю и вручную после попадания workflow в основную ветку. Артефакт `transport-upstreams.json` содержит ревизии, последний релиз, состояния отслеживаемых issues, ссылки на сравнения и изменения по заданным путям. В нём отмечаются частичные ошибки и ограничения выдачи GitHub. Просмотр новых файлов и обновление ревизии в [инвентаре](upstreams.json) выполняются после проверки исходников. [Workflow](../../.github/workflows/transport-upstreams.yml) · [Сборщик отчёта](../../scripts/check_transport_upstreams.py)

## Приоритеты после пилота

Выбор первого кандидата зависит от задачи. Обычный TURN остаётся опциональным стендовым пилотом. Таблица фиксирует следующие проверки, по которым можно будет принять решение о поставке.

| Задача | С чего начать | Что подтвердить |
|---|---|---|
| Резервная связь из российской сети, когда обычный VLESS перестаёт работать | Проверить TurnRelay с тем же VLESS-профилем по прямому и резервному пути. Отдельно сравнить Hiddify Call Tunnel и TurnRelay с разрешённым сервисным реле. | Фиксировать прикладной ответ, доступность контрольного сервера и восстановление после обрыва. Белый список — частный случай ограничения. Результаты первого опыта на Windows приведены в [отчёте TurnRelay](turnrelay.md). |
| Совместимость TrustTunnel с официальным сервером | Использовать адаптер с закреплённой библиотекой на стабильной базе. | Проверить HTTP/2, HTTP/3, проверку сертификата и смену сети с официальным Rust-сервером. |
| Измерить надёжность DNS-туннелей на целевой линии | Сравнить DNSTT с настроенным `fallback_resolvers` и Soar с явно заданными резолверами на одной делегации. | Измерить время восстановления после отказа резолвера и проверить адреса назначения DNS-запросов. |

По остальным кандидатам сохранены [сравнение 12 протоколов Hiddify и причины приоритета](hiddify.md), [матрица сторонних проектов](transport-projects.md) и [изменения для VPNRouter и vpnctl](transport-management.md).

| Приоритет | Следующий результат | Условие решения |
|---|---|---|
| P0 | Надёжное применение конфигурации в VPNRouter и проверка базы зависимостей | Обработчик `PUT /configs` в этом ядре возвращает 204 без применения файла. Подтвердить фактический тег и маршрут после контролируемого перезапуска и после отката. Отдельно устранить пять показаний сканера или установить границы достижимости. |
| P1 | Приёмка TURN на целевых шлюзах и мобильной сети | Подтвердить достижимость разрешённого оператором реле на линии с активным белым списком, hostname/TLS, надёжность холодного старта, MTU, потери, p95 RTT, RSS/CPU и отсутствие пакетов в обход TUN при потере DNS/реле. Фиксировать сеть, время и выбранный профиль без секретов. |
| P1 | Подписки, инвентаризация и диагностика | Привязать выдачу к возможности конкретной клиентской сборки. Проверять UDP либо верхний WG endpoint. Пройти импорт, деградацию, переключение selector и откат. Использовать существующие CLI/API и статистику. [Матрица управления](transport-management.md) |
| P1 | Следующий стабильный sing-box | Повторить проверку границы, WireGuard/AWG, XHTTP, DNSTT и TURN. Взять зрелый CONNECT-IP из upstream при выпуске подходящей стабильной версии. |
| P2 | Альтернатива на другом носителе | Сначала сравнить Soar с уже имеющимся DNSTT на том же resolver. Из Call Tunnel, OLCRTC, HydraCore выбирать только при выделяемом Go API, проверяемом peer и соблюдении правил используемого сервиса. Для OpenFlux важны сквозное шифрование до своего peer и управление DNS/dialer. |
| P2 | Многоканальность | Сравнить отказ одного пути, реальный выигрыш скорости, расход памяти и время восстановления у Bond с существующими selector/urltest. Вести одно общее решение маршрутизации. |

[tr]: https://github.com/romanrublev/turnrelay/tree/4c3dc7ad19f564bf6a1e82ab53038cb85a835420
[trci]: https://github.com/romanrublev/turnrelay/blob/4c3dc7ad19f564bf6a1e82ab53038cb85a835420/.github/workflows/ci.yml
[trreg]: https://github.com/romanrublev/turnrelay/blob/4c3dc7ad19f564bf6a1e82ab53038cb85a835420/singbox/register.go
[trout]: https://github.com/romanrublev/turnrelay/blob/4c3dc7ad19f564bf6a1e82ab53038cb85a835420/singbox/outbound.go
[trmod]: https://github.com/romanrublev/turnrelay/blob/4c3dc7ad19f564bf6a1e82ab53038cb85a835420/singbox/go.mod
[trroot]: https://github.com/romanrublev/turnrelay/blob/4c3dc7ad19f564bf6a1e82ab53038cb85a835420/go.mod
[trdial]: https://github.com/romanrublev/turnrelay/blob/4c3dc7ad19f564bf6a1e82ab53038cb85a835420/dialer.go
[trexit]: https://github.com/romanrublev/turnrelay/tree/4c3dc7ad19f564bf6a1e82ab53038cb85a835420/exit
[trrelay]: https://github.com/romanrublev/turnrelay/blob/4c3dc7ad19f564bf6a1e82ab53038cb85a835420/relay/relay.go
[trdtls]: https://github.com/romanrublev/turnrelay/blob/4c3dc7ad19f564bf6a1e82ab53038cb85a835420/obfs/dtls.go
[trsec]: https://github.com/romanrublev/turnrelay/blob/4c3dc7ad19f564bf6a1e82ab53038cb85a835420/SECURITY.md
[trnotice]: https://github.com/romanrublev/turnrelay/blob/4c3dc7ad19f564bf6a1e82ab53038cb85a835420/NOTICE
[trperf]: https://github.com/romanrublev/turnrelay/blob/4c3dc7ad19f564bf6a1e82ab53038cb85a835420/docs/sing-box-rfc.md
[trpool]: https://github.com/romanrublev/turnrelay/blob/4c3dc7ad19f564bf6a1e82ab53038cb85a835420/mux/pool.go
[oldtr]: https://github.com/romanrublev/turnrelay/tree/840e5646d9e1d6f603d51c3c279762dda149d95f
[pion]: https://github.com/pion/turn/tree/f00fda475f1eb3eaa20daac3cd1c0f6a101b9db8
[pionclient]: https://github.com/pion/turn/blob/f00fda475f1eb3eaa20daac3cd1c0f6a101b9db8/client.go
[pionmod]: https://github.com/pion/turn/blob/f00fda475f1eb3eaa20daac3cd1c0f6a101b9db8/go.mod
[pionlic]: https://github.com/pion/turn/blob/f00fda475f1eb3eaa20daac3cd1c0f6a101b9db8/LICENSE
