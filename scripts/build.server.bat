set GO111MODULE=auto
for /F %%i in ('git rev-parse HEAD') do ( set COMMIT=%%i)



set GOOS=darwin

set GOARCH=arm64
go build -ldflags "-s -w -X 'oes/server/config.COMMIT=%COMMIT%'" -tags=jsoniter -o ./releases/server_darwin_arm64 oes/server
set GOARCH=amd64
go build -ldflags "-s -w -X 'oes/server/config.COMMIT=%COMMIT%'" -tags=jsoniter -o ./releases/server_darwin_amd64 oes/server



set GOOS=linux

set GOARCH=arm
go build -ldflags "-s -w -X 'oes/server/config.COMMIT=%COMMIT%'" -tags=jsoniter -o ./releases/server_linux_arm oes/Server
set GOARCH=386
go build -ldflags "-s -w -X 'oes/server/config.COMMIT=%COMMIT%'" -tags=jsoniter -o ./releases/server_linux_i386 oes/Server
set GOARCH=arm64
go build -ldflags "-s -w -X 'oes/server/config.COMMIT=%COMMIT%'" -tags=jsoniter -o ./releases/server_linux_arm64 oes/Server
set GOARCH=amd64
go build -ldflags "-s -w -X 'oes/server/config.COMMIT=%COMMIT%'" -tags=jsoniter -o ./releases/server_linux_amd64 oes/Server



set GOOS=windows

set GOARCH=arm
go build -ldflags "-s -w -X 'oes/server/config.COMMIT=%COMMIT%'" -tags=jsoniter -o ./releases/server_windows_arm.exe oes/Server
set GOARCH=386
go build -ldflags "-s -w -X 'oes/server/config.COMMIT=%COMMIT%'" -tags=jsoniter -o ./releases/server_windows_i386.exe oes/Server
set GOARCH=arm64
go build -ldflags "-s -w -X 'oes/server/config.COMMIT=%COMMIT%'" -tags=jsoniter -o ./releases/server_windows_arm64.exe oes/Server
set GOARCH=amd64
go build -ldflags "-s -w -X 'oes/server/config.COMMIT=%COMMIT%'" -tags=jsoniter -o ./releases/server_windows_amd64.exe oes/Server
