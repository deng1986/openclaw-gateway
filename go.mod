module gateway

go 1.16

require (
	github.com/go-redis/redis/v8 v8.11.5
	github.com/gorilla/websocket v1.5.3 // indirect
	github.com/jackc/pgx/v4 v4.18.3
	github.com/larksuite/oapi-sdk-go/v3 v3.6.1 // indirect
)

replace (
	golang.org/x/crypto => golang.org/x/crypto v0.0.0-20210711020723-a769d52b0f97
	golang.org/x/net => golang.org/x/net v0.0.0-20210428140749-89ef3d95e781
	golang.org/x/sys => golang.org/x/sys v0.0.0-20210630005230-0f9fa26af87c
	golang.org/x/text => golang.org/x/text v0.3.8
)
