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

## Настройка Auth0 для варианта v2

1. В **Applications → APIs** создайте API с подписью **RS256**. Скопируйте
   его **Identifier** в `OIDC_AUDIENCE`. Например,
   `https://rsoi-lab5.example/api`. Этот идентификатор используется в токене.
2. В **Applications → Applications** создайте **Regular Web Application**
   для Postman. Включите грант **Password**, выберите **Client Secret Post**
   для аутентификации на token endpoint и скопируйте **Domain**, **Client ID**
   и **Client Secret**. Включите для приложения базу пользователей,
   например `Username-Password-Authentication`. В **Tenant Settings →
   General → Default Directory** укажите её имя. В **User Management →
   Users** заведите тестового пользователя в этой базе. Если Dashboard требует
   **Allowed Callback URLs**, укажите `http://localhost:8080/api/v1/callback`.
   Запрос коллекции использует прямой обмен в `/oauth/token`.
3. Откройте `https://<domain>/.well-known/openid-configuration`. Скопируйте
   `issuer` в `OIDC_ISSUER` в точности, включая завершающий слеш. При
   необходимости задайте `OIDC_JWKS_URL` значением `jwks_uri`. Стандартный
   путь Auth0 к ключам — `/.well-known/jwks.json`.

Пользователь приложения определяется по `sub` проверенного access token.
При первом обращении сервис лояльности создаёт счёт для этого идентификатора.

### Локальный запуск

Передайте переменные `OIDC_ISSUER` и `OIDC_AUDIENCE` в окружении или в локальном файле `.env`,
который исключён из Git. Запустите `make up`, а затем `make health`.
Gateway доступен на `http://localhost:8080`.

Для ручного прогона импортируйте файлы из `v2/postman/` и задайте переменные окружения.

| Поле Postman | Значение |
| --- | --- |
| `identityProviderUrl` | `https://<domain>` без завершающего слеша |
| `audience` | API Identifier |
| `clientId`, `clientSecret` | Пара приложения **Regular Web Application** |
| `username`, `password` | Данные тестового пользователя |
| `serviceUrl` | `http://localhost:8080` или HTTPS-адрес развёрнутого Gateway |

Запустите первый запрос коллекции. Auth0 должен вернуть HTTP 200 и
`access_token`. Коллекция сохраняет его для следующих запросов.
Локальный прогон `make test-system` использует временный PostgreSQL и
тестовый OIDC-провайдер. Для прогона нужны PostgreSQL tools, `make tools`
и свободные loopback-порты сервисов. `make check` запускает проверки Go и сборку,
а `make helm-check compose-check` проверяет конфигурацию развёртывания.

### Развёртывание в Kubernetes

В целевом namespace создайте ConfigMap `lab5-oidc` с
`OIDC_ISSUER`, `OIDC_AUDIENCE` и, при необходимости, `OIDC_JWKS_URL`.
Для варианта с фоновыми повторами дополнительно задайте `OIDC_WORKER_CLIENT_ID`
в ConfigMap и `OIDC_WORKER_CLIENT_SECRET` в Secret `gateway-oidc-worker`.
Токен M2M-клиента допускается только к внутренним операциям отмены.

Чарты рассчитаны на Traefik и отдельные базы сервисов в одном PostgreSQL.
Чарт PostgreSQL по умолчанию использует класс хранения `yc-network-ssd`.
Создайте секреты БД с помощью `./scripts/create-db-secrets.py <namespace>`
и установите чарт `charts/postgres`. Образы скачиваются из публичного
репозитория Docker Hub. Для приватного репозитория укажите секрет реестра
в `imagePullSecrets` в values каждого сервиса.

Укажите репозиторий образов в `image.repository` в файлах `deploy/values/`.
После публикации образов с тегами `<сервис>-<суффикс>` запустите
`NAMESPACE=<namespace> IMAGE_TAG=<суффикс> ./scripts/deploy.sh`.
Подам нужен исходящий HTTPS к Auth0 для загрузки ключей.

Для GitHub Classroom заполните **Actions variables**
`AUTH0_DOMAIN` (имя хоста без схемы),
`OIDC_AUDIENCE` и `AUTH0_CLIENT_ID` (Regular Web Application).
В **Actions secrets** добавьте `AUTH0_CLIENT_SECRET`, `AUTH0_TEST_USERNAME`
и `AUTH0_TEST_PASSWORD`. Runner поднимает тестовый стенд через Docker Compose
и запускает Newman через loopback. Чтобы проверить развернутый Gateway с публичным
TLS, задайте его HTTPS-адрес в Actions variable `LAB5_SERVICE_URL`.
