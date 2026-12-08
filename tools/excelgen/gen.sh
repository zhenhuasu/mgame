#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/../.."

PATH="$(go env GOPATH)/bin:$PATH"
mkdir -p gamedata/pb data/generated

# Data protobuf 独立于 proto/ 的网络消息，避免 protoc-gen-msg 注册到 msgid.go。
protoc -I data/proto \
  --descriptor_set_out=data/generated/gamedata.desc --include_imports \
  --gogofaster_out=paths=source_relative:gamedata/pb \
  common.proto items.proto tasks.proto activities.proto payments.proto

gofmt -w gamedata/pb/*.go

python3 tools/excelgen/gen.py --descriptor data/generated/gamedata.desc "$@"
