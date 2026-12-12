#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/../.."

PATH="$(go env GOPATH)/bin:$PATH"
mkdir -p gamedata/pb data/generated

# 1) Excel schema 行 → 按表拆分的 *.proto。data/excel/*.xlsx 才是唯一 schema 源。
rm -f data/generated/*.proto
python3 tools/excelgen/gen.py \
  --emit-proto-dir data/generated \
  --schema-json data/generated/schema.json \
  --go-schema gamedata/schema_gen.go \
  --go-loaders gamedata/load_gen.go \
  --go-validators gamedata/validate_gen.go \
  --go-data gamedata/dataconfig_gen.go
gofmt -w gamedata/schema_gen.go gamedata/load_gen.go gamedata/validate_gen.go gamedata/dataconfig_gen.go

# 2) *.proto → descriptor + Go 类型。先清掉旧生成文件，避免同一 message 重复定义。
rm -f gamedata/pb/*.pb.go
protoc -I data/generated \
  --descriptor_set_out=data/generated/gamedata.desc --include_imports \
  --gogofaster_out=paths=source_relative:gamedata/pb \
  data/generated/*.proto
gofmt -w gamedata/pb/*.go

# 3) descriptor + Excel 数据 → *.pb
python3 tools/excelgen/gen.py --descriptor data/generated/gamedata.desc "$@"
