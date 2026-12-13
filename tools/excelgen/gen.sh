#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/../.."

PATH="$(go env GOPATH)/bin:$PATH"
mkdir -p gamedata/pb data/generated worlddata/pb data/world_generated

# 1) 通用数据表：Excel schema 行 → 按表拆分的 *.proto。
#    data/excel/*.xlsx 才是唯一 schema 源；默认 group=gamedata。
rm -f data/generated/*.proto
python3 tools/excelgen/gen.py \
  --group gamedata \
  --emit-proto-dir data/generated \
  --schema-json data/generated/schema.json \
  --go-schema gamedata/schema_gen.go \
  --go-loaders gamedata/load_gen.go \
  --go-validators gamedata/validate_gen.go \
  --go-data gamedata/dataconfig_gen.go
gofmt -w gamedata/schema_gen.go gamedata/load_gen.go gamedata/validate_gen.go gamedata/dataconfig_gen.go

# 2) 通用数据表：*.proto → descriptor + Go 类型。
rm -f gamedata/pb/*.pb.go
protoc -I data/generated \
  --descriptor_set_out=data/generated/gamedata.desc --include_imports \
  --gogofaster_out=paths=source_relative:gamedata/pb \
  data/generated/*.proto
gofmt -w gamedata/pb/*.go

# 3) 通用数据表：descriptor + Excel 数据 → *.pb。
python3 tools/excelgen/gen.py --group gamedata --descriptor data/generated/gamedata.desc "$@"

# 4) 世界地图数据表：独立 proto package / Go 包，避免 activity/pay 被强制加载。
#    world.xlsx 在 __meta__ 里声明 group=world、package=mgame.world。
rm -f data/world_generated/*.proto
python3 tools/excelgen/gen.py \
  --group world \
  --emit-proto-dir data/world_generated \
  --schema-json data/world_generated/schema.json \
  --go-schema worlddata/schema_gen.go \
  --go-loaders worlddata/load_gen.go \
  --go-validators worlddata/validate_gen.go \
  --go-data worlddata/dataconfig_gen.go \
  --go-package "github.com/zhenhuasu/mgame/worlddata/pb;pb" \
  --go-data-package worlddata \
  --go-pb-import "github.com/zhenhuasu/mgame/worlddata/pb"
gofmt -w worlddata/schema_gen.go worlddata/load_gen.go worlddata/validate_gen.go worlddata/dataconfig_gen.go

rm -f worlddata/pb/*.pb.go
protoc -I data/world_generated \
  --descriptor_set_out=data/world_generated/worlddata.desc --include_imports \
  --gogofaster_out=paths=source_relative:worlddata/pb \
  data/world_generated/*.proto
gofmt -w worlddata/pb/*.go

python3 tools/excelgen/gen.py \
  --group world \
  --descriptor data/world_generated/worlddata.desc \
  "$@"
