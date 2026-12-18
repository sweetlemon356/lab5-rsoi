# Лабораторная работа #5

![GitHub Classroom Workflow](../../workflows/GitHub%20Classroom%20Workflow/badge.svg?branch=master)

## OAuth2 Authorization

### Формулировка

На базе [Лабораторной работы #4](https://github.com/sweetlemon356/lab4-rsoi) реализовать OAuth2 token-based
авторизацию.

* Для авторизации использовать OpenID Connect, в роли Identity Provider использовать стороннее решение.
* На Identity Provider настроить
  использование [Resource Owner Password flow](https://auth0.com/docs/authorization/flows/resource-owner-password-flow)
  (в одном запросе передается `clientId`, `clientSecret`, `username`, `password`).
* Все методы `/api/**` (кроме `/api/v1/authorize` и `/api/v1/callback`) на всех сервисах закрыть token-based
  авторизацией.
* В качестве токена использовать [JWT](https://jwt.io/introduction), для валидации токена
  использовать [JWKs](https://auth0.com/docs/security/tokens/json-web-tokens/json-web-key-sets), _запрос к Identity
  Provider делать не нужно_.
* JWT токен пробрасывать между сервисами, при получении запроса валидацию токена так же реализовать через JWKs.
* Убрать заголовок `X-User-Name` и получать пользователя из JWT-токена.
* Если авторизация некорректная (отсутствие токена, ошибка валидации JWT токена, закончилось время жизни токена
  (поле `exp` в payload)), то отдавать 401 ошибку.
* В `scope` достаточно указывать `openid profile email`.

### Требования

1. Для автоматических прогонов тестов в файле [autograding.json](.github/classroom/autograding.json)
   и [classroom.yml](.github/workflows/classroom.yml) заменить `<variant>` на ваш вариант.
1. Код хранить на Github, для сборки использовать Github Actions.
1. Каждый сервис должен быть завернут в docker.
1. В classroom.yml дописать шаги на сборку, прогон unit-тестов.

### Пояснения

1. В роли Identity Provider можно использовать любое решение, вот несколько рабочих вариантов:
    1. [Okta](https://developer.okta.com/docs/guides/)
    2. [Auth0](https://auth0.com/developers)
2. Для получения metadata для OpenID Connect можно
   использовать [Well-Known URI](https://auth0.com/docs/security/tokens/json-web-tokens/locate-json-web-key-sets):
   `https://[base-server-url]/.well-known/openid-configuration`.
3. Из Well-Known metadata можно получить Issuer URI и JWKs URI.
4. Для реализации OAuth2 можно использовать сторонние библиотеки.

### Прием задания

1. При получении задания у вас создается fork этого репозитория для вашего пользователя.
2. После того как все тесты успешно завершатся, в Github Classroom на Dashboard будет отмечено успешное выполнение
   тестов.

### Варианты заданий

Распределение вариантов заданий аналогично [ЛР #2](https://github.com/bmstu-rsoi/lab2-template).

## Запуск перенесённого проекта v2

В проекте четыре сервиса бронирования гостиниц и PostgreSQL. Чтобы собрать их
и запустить локально, выполните `make up`. Gateway доступен на
`http://localhost:8080`. Команда `make health` проверяет готовность сервисов.

Команда `make check` запускает проверки Go и собирает все четыре сервиса.
`make helm-check` проверяет чарты из `charts/` с параметрами из
`deploy/values/`. Для запуска нужны Helm, Python 3 и PyYAML.

Исходные API-сценарии ЛР4 находятся в `tests/postman/`. Для прогона
с временным PostgreSQL выполните `make tools`, затем `make test-system`.
Коллекция для задания ЛР5 находится в `v2/postman/` и проверяет OAuth2.

Перенесённое приложение использует `X-User-Name`. Для прохождения
проверок ЛР5 требуется реализовать OAuth2 и настроить Identity Provider.

### Развёртывание в Kubernetes

Чарты рассчитаны на Traefik и отдельные базы сервисов в одном PostgreSQL.
Чарт PostgreSQL по умолчанию использует класс хранения `yc-network-ssd`.
В целевом namespace создайте секреты БД с помощью
`./scripts/create-db-secrets.py <namespace>`, добавьте секрет Docker Registry
`dockerhub-pull` и установите чарт `charts/postgres`.

Укажите репозиторий образов в `image.repository` в файлах `deploy/values/`.
После публикации образов с тегами `<сервис>-<суффикс>` запустите
`NAMESPACE=<namespace> IMAGE_TAG=<суффикс> ./scripts/deploy.sh`.
`deploy/ci-rbac.yaml` содержит права для CI в namespace `test`.
