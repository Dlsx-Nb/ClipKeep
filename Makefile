VERSION ?= 1.0.0
APP_NAME := 拾笺.exe

.PHONY: test build release clean

test:
	go test -v ./internal/clipkeep/...

build:
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -ldflags="-H windowsgui -s -w" -trimpath -o $(APP_NAME) .

release:
	powershell -NoProfile -ExecutionPolicy Bypass -File ./build.ps1 -Release -Version $(VERSION)

clean:
	powershell -NoProfile -Command "Remove-Item -Recurse -Force -ErrorAction SilentlyContinue dist, '$(APP_NAME)'"
