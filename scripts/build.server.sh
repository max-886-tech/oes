export GO111MODULE=auto
export COMMIT=`git rev-parse HEAD`



export GOOS=darwin

export GOARCH=arm64
go build -ldflags "-s -w -X 'oes/server/config.COMMIT=$COMMIT'" -tags=jsoniter -o ./releases/server_darwin_arm64 oes/server
export GOARCH=amd64
go build -ldflags "-s -w -X 'oes/server/config.COMMIT=$COMMIT'" -tags=jsoniter -o ./releases/server_darwin_amd64 oes/server



export GOOS=linux

export GOARCH=arm
go build -ldflags "-s -w -X 'oes/server/config.COMMIT=$COMMIT'" -tags=jsoniter -o ./releases/server_linux_arm oes/server
export GOARCH=386
go build -ldflags "-s -w -X 'oes/server/config.COMMIT=$COMMIT'" -tags=jsoniter -o ./releases/server_linux_i386 oes/server
export GOARCH=arm64
go build -ldflags "-s -w -X 'oes/server/config.COMMIT=$COMMIT'" -tags=jsoniter -o ./releases/server_linux_arm64 oes/server
export GOARCH=amd64
go build -ldflags "-s -w -X 'oes/server/config.COMMIT=$COMMIT'" -tags=jsoniter -o ./releases/server_linux_amd64 oes/server



export GOOS=windows

export GOARCH=arm
go build -ldflags "-s -w -X 'oes/server/config.COMMIT=$COMMIT'" -tags=jsoniter -o ./releases/server_windows_arm.exe oes/server
export GOARCH=386
go build -ldflags "-s -w -X 'oes/server/config.COMMIT=$COMMIT'" -tags=jsoniter -o ./releases/server_windows_i386.exe oes/server
export GOARCH=arm64
go build -ldflags "-s -w -X 'oes/server/config.COMMIT=$COMMIT'" -tags=jsoniter -o ./releases/server_windows_arm64.exe oes/server
export GOARCH=amd64
go build -ldflags "-s -w -X 'oes/server/config.COMMIT=$COMMIT'" -tags=jsoniter -o ./releases/server_windows_amd64.exe oes/server
