module henukit.dev/portal-summary/online-budget

go 1.26.12

replace henukit.dev/portal-summary => ../../../services/portal-summary

replace henukit.dev/quizcraft => ../../../products/quizcraft/go-service

replace henukit.dev/platform-core => ../../../services/platform-core

replace henukit.dev/library => ../../../services/library

require (
	github.com/jackc/pgx/v5 v5.10.0
	github.com/redis/go-redis/v9 v9.20.1
	golang.org/x/crypto v0.55.0
	henukit.dev/portal-summary v0.0.0-00010101000000-000000000000
	henukit.dev/quizcraft v0.0.0-00010101000000-000000000000
)

require (
	github.com/alibabacloud-go/debug v1.0.1 // indirect
	github.com/alibabacloud-go/tea v1.2.2 // indirect
	github.com/aliyun/alibabacloud-oss-go-sdk-v2 v1.5.3 // indirect
	github.com/aliyun/credentials-go v1.4.12 // indirect
	github.com/cespare/xxhash/v2 v2.3.0 // indirect
	github.com/json-iterator/go v1.1.12 // indirect
	github.com/modern-go/concurrent v0.0.0-20180228061459-e0a39a4cb421 // indirect
	github.com/modern-go/reflect2 v1.0.2 // indirect
	go.uber.org/atomic v1.11.0 // indirect
	golang.org/x/net v0.57.0 // indirect
	golang.org/x/sys v0.47.0 // indirect
	golang.org/x/time v0.4.0 // indirect
	gopkg.in/ini.v1 v1.67.0 // indirect
)

require (
	github.com/go-chi/chi/v5 v5.3.2 // indirect
	github.com/golang-jwt/jwt/v5 v5.3.0 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/jackc/pgpassfile v1.0.0 // indirect
	github.com/jackc/pgservicefile v0.0.0-20240606120523-5a60cdf6a761 // indirect
	github.com/jackc/puddle/v2 v2.2.2 // indirect
	golang.org/x/sync v0.22.0 // indirect
	golang.org/x/text v0.41.0 // indirect
	henukit.dev/library v0.0.0
	henukit.dev/platform-core v0.0.0
)
