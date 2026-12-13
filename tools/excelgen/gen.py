#!/usr/bin/env python3
"""Excel 数据表 → 按表拆分的 protobuf → 二进制数据生成器。

流程：
1. `gen.sh` 先调用本脚本 `--emit-proto-dir`，从 Excel 第 3 行 schema 生成
   `data/generated/{common,activities,items,payments,tasks}.proto`；
2. protoc 编译这些 proto，生成 `gamedata/pb/*.go` 和 descriptor；
3. 本脚本再以 `--descriptor` 读取 descriptor，把 Excel 数据写成 `*.pb`。

Excel 约定：
- 第 1 行：`__meta__` 元数据；
- 第 2 行：字段名；
- 第 3 行：字段 schema（本脚本的 DSL，见 `schema.py`）；
- 第 4 行起：数据。
"""

from __future__ import annotations

import argparse
import ast
import json
import re
import sys
from dataclasses import dataclass
from datetime import datetime
from pathlib import Path
from typing import Any, Dict, Iterable, List, Optional, Tuple

import openpyxl
from google.protobuf import descriptor_pb2, descriptor_pool, message_factory
from google.protobuf.descriptor import FieldDescriptor

sys.path.insert(0, str(Path(__file__).resolve().parent))

from schema import (  # noqa: E402
    FieldSpec,
    MessageSpec,
    Modifier,
    Schema,
    SchemaError,
    TableMeta,
    compile_schema,
    generate_go_dataconfig,
    generate_go_loaders,
    generate_go_schema,
    generate_go_validators,
    generate_proto_files,
)

META_MARKER = "__meta__"
META_KEYS = {
    "table",
    "output",
    "repeated",
    "version",
    "row",
    "common",
    "package",
    "proto",
    "api",
    "group",
}


class DataError(Exception):
    """数据表内容或元数据不合法。"""


@dataclass
class WorkbookData:
    path: Path
    meta: TableMeta
    headers: List[str]
    schemas: List[str]
    records: List[Tuple[int, Dict[str, Any]]]


@dataclass
class LoadedTable:
    path: Path
    meta: TableMeta
    spec: MessageSpec
    rows: List["LoadedRow"]
    message: Any

    @property
    def short_name(self) -> str:
        return self.meta.table.rsplit(".", 1)[-1]


@dataclass
class LoadedRow:
    number: int
    raw: Dict[str, Any]
    message: Any


def is_blank(value: Any) -> bool:
    return value is None or (isinstance(value, str) and value.strip() == "")


def cell_text(value: Any, field: str, row: int) -> str:
    if value is None:
        return ""
    if isinstance(value, bool):
        return "true" if value else "false"
    return str(value).strip()


def cell_int(value: Any, field: str, row: int) -> int:
    if isinstance(value, bool):
        raise DataError(f"row {row}: {field} must be an integer")
    if isinstance(value, int):
        return value
    if isinstance(value, float):
        if not value.is_integer():
            raise DataError(f"row {row}: {field} must be an integer")
        return int(value)
    if isinstance(value, str):
        try:
            return int(value.strip())
        except ValueError as exc:
            raise DataError(f"row {row}: {field} must be an integer") from exc
    raise DataError(f"row {row}: {field} must be an integer")


def cell_float(value: Any, field: str, row: int) -> float:
    if isinstance(value, bool):
        raise DataError(f"row {row}: {field} must be a number")
    if isinstance(value, (int, float)):
        return float(value)
    if isinstance(value, str):
        try:
            return float(value.strip())
        except ValueError as exc:
            raise DataError(f"row {row}: {field} must be a number") from exc
    raise DataError(f"row {row}: {field} must be a number")


def cell_bool(value: Any, field: str, row: int) -> bool:
    if isinstance(value, bool):
        return value
    if isinstance(value, int) and value in (0, 1):
        return bool(value)
    if isinstance(value, str):
        text = value.strip().lower()
        if text in {"true", "1", "yes", "y"}:
            return True
        if text in {"false", "0", "no", "n"}:
            return False
    raise DataError(f"row {row}: {field} must be true/false")


def parse_json_like(value: Any, field: str, row: int) -> Any:
    if isinstance(value, (list, tuple, dict)):
        return value
    if not isinstance(value, str):
        raise DataError(f"row {row}: {field} must be an array/object")
    text = value.strip()
    try:
        return json.loads(text)
    except json.JSONDecodeError:
        try:
            return ast.literal_eval(text)
        except (ValueError, SyntaxError) as exc:
            raise DataError(f"row {row}: {field} is not a valid array/object") from exc


def parse_array(value: Any, field: str, row: int) -> List[Any]:
    parsed = parse_json_like(value, field, row)
    if not isinstance(parsed, (list, tuple)):
        raise DataError(f"row {row}: {field} must be an array")
    return list(parsed)


def parse_object(value: Any, field: str, row: int) -> Dict[str, Any]:
    parsed = parse_json_like(value, field, row)
    if not isinstance(parsed, dict):
        raise DataError(f"row {row}: {field} must be an object")
    return parsed


def parse_rfc3339(value: str, field: str, row: int) -> datetime:
    try:
        parsed = datetime.fromisoformat(value.replace("Z", "+00:00"))
    except ValueError as exc:
        raise DataError(f"row {row}: {field} must be RFC3339") from exc
    if parsed.tzinfo is None:
        raise DataError(f"row {row}: {field} must include timezone")
    return parsed


def parse_time(value: str, field: str, row: int) -> int:
    try:
        parsed = datetime.strptime(value, "%H:%M:%S")
    except ValueError as exc:
        raise DataError(f"row {row}: {field} must be HH:MM:SS") from exc
    return parsed.hour * 3600 + parsed.minute * 60 + parsed.second


def parse_meta(row: Tuple[Any, ...], path: Path) -> TableMeta:
    marker = cell_text(row[0] if row else None, "meta", 1).lower()
    if marker != META_MARKER:
        raise DataError(
            f"{path}: first non-empty row must be '{META_MARKER}' metadata, got {marker!r}"
        )
    meta: Dict[str, str] = {}
    for value in row[1:]:
        text = cell_text(value, "meta", 1)
        if text == "":
            continue
        if "=" not in text:
            raise DataError(f"{path}: invalid metadata cell {text!r}, expected key=value")
        key, raw = text.split("=", 1)
        key = key.strip().lower()
        if key not in META_KEYS:
            raise DataError(f"{path}: unknown metadata key {key!r}")
        if key in meta:
            raise DataError(f"{path}: duplicate metadata key {key!r}")
        meta[key] = raw.strip()

    common = meta.get("common", "").lower() in {"1", "true", "yes"}
    table = meta.get("table", "")
    output = meta.get("output", "") or f"{path.stem}.pb"
    repeated = meta.get("repeated", "")
    version = cell_int(meta.get("version", "1"), "version", 1)
    if not common:
        if table == "":
            raise DataError(f"{path}: metadata table is required")
        if repeated == "":
            raise DataError(f"{path}: metadata repeated is required")
    return TableMeta(
        table=table,
        output=output,
        repeated=repeated,
        version=version,
        row=meta.get("row", ""),
        common=common,
        package=meta.get("package", "mgame.data"),
        proto=meta.get("proto", ""),
        api=meta.get("api", ""),
        group=meta.get("group", "gamedata") or "gamedata",
    )


def read_workbook(path: Path) -> WorkbookData:
    if not path.exists():
        raise DataError(f"file not found: {path}")
    workbook = openpyxl.load_workbook(path, read_only=True, data_only=True)
    try:
        rows = list(workbook.active.iter_rows(values_only=True))
    finally:
        workbook.close()

    def row_empty(row: Tuple[Any, ...]) -> bool:
        return all(is_blank(value) for value in row)

    first = next((i for i, row in enumerate(rows) if not row_empty(row)), -1)
    if first < 0:
        raise DataError(f"{path}: empty workbook")
    meta = parse_meta(rows[first], path)

    header_index = next(
        (i for i in range(first + 1, len(rows)) if not row_empty(rows[i])), -1
    )
    if header_index < 0:
        raise DataError(f"{path}: missing column header row")
    headers = [cell_text(v, "header", header_index + 1) for v in rows[header_index]]

    schema_index = header_index + 1
    if schema_index >= len(rows) or row_empty(rows[schema_index]):
        raise DataError(f"{path}: missing schema row immediately after header")
    schema_row = rows[schema_index]
    schemas = [
        cell_text(schema_row[i], "schema", schema_index + 1) if i < len(schema_row) else ""
        for i in range(len(headers))
    ]

    seen = set()
    for name in headers:
        if name == "":
            continue
        if name in seen:
            raise DataError(f"{path}: duplicate column {name!r}")
        seen.add(name)

    index_by_name = {name: i for i, name in enumerate(headers) if name}
    records: List[Tuple[int, Dict[str, Any]]] = []
    for offset, row in enumerate(rows[schema_index + 1 :], start=schema_index + 2):
        if row_empty(row):
            continue
        record = {
            name: row[index] if index < len(row) else None
            for name, index in index_by_name.items()
        }
        records.append((offset, record))
    return WorkbookData(path=path, meta=meta, headers=headers, schemas=schemas, records=records)


def collect_workbooks(excel_dir: Path) -> List[Path]:
    if not excel_dir.is_dir():
        raise DataError(f"excel directory not found: {excel_dir}")
    # _common.xlsx 必须最先加载，表 schema 才能引用共享 message。
    files = [
        path
        for path in sorted(excel_dir.glob("*.xlsx"))
        if not path.name.startswith("~$") and not path.name.startswith(".~")
    ]
    files.sort(key=lambda p: (p.name != "_common.xlsx", p.name))
    if not files:
        raise DataError(f"{excel_dir}: no .xlsx files")
    return files


def validate_table_ids(workbooks: List[WorkbookData]) -> None:
    for book in workbooks:
        if book.meta.common:
            continue
        if not book.headers or book.headers[0].strip() != "id":
            raise DataError(f"{book.path}: first column must be id")
        schema = book.schemas[0].strip()
        if not schema.startswith("int64"):
            raise DataError(f"{book.path}: id schema must be int64")


def load_schema(excel_dir: Path, group: Optional[str] = None) -> Tuple[Schema, List[WorkbookData]]:
    workbooks = [read_workbook(path) for path in collect_workbooks(excel_dir)]
    if group is not None:
        workbooks = [book for book in workbooks if book.meta.group == group]
        if not workbooks:
            raise DataError(f"{excel_dir}: no workbooks in group {group!r}")
    validate_table_ids(workbooks)
    common: List[Tuple[str, str]] = []
    tables: List[Tuple[TableMeta, List[str], List[str]]] = []
    package = "mgame.data"
    for book in workbooks:
        if book.meta.common:
            package = book.meta.package or package
            for header, cell in zip(book.headers, book.schemas):
                if header == "":
                    continue
                if cell == "":
                    raise DataError(f"{book.path}: common {header!r} schema required")
                common.append((header, cell))
        else:
            if not common and not tables:
                package = book.meta.package or package
            tables.append((book.meta, book.headers, book.schemas))
    schema = compile_schema(package, common, tables)
    return schema, workbooks


def load_descriptor_pool(path: Path) -> descriptor_pool.DescriptorPool:
    if not path.exists():
        raise DataError(f"descriptor set not found: {path}")
    descriptor_set = descriptor_pb2.FileDescriptorSet()
    descriptor_set.ParseFromString(path.read_bytes())
    pool = descriptor_pool.DescriptorPool()
    pending = list(descriptor_set.file)
    while pending:
        progressed = False
        for file_proto in list(pending):
            try:
                pool.Add(file_proto)
            except Exception:
                continue
            pending.remove(file_proto)
            progressed = True
        if not progressed:
            raise DataError(f"{path}: cannot resolve descriptor dependencies")
    return pool


def message_class(pool: descriptor_pool.DescriptorPool, full_name: str) -> Any:
    try:
        descriptor = pool.FindMessageTypeByName(full_name)
    except KeyError as exc:
        raise DataError(f"message {full_name!r} not found in descriptor set") from exc
    return message_factory.GetMessageClass(descriptor)


def find_message(schema: Schema, name: str) -> MessageSpec:
    spec = schema.messages.get(name)
    if spec is None:
        raise DataError(f"message {name!r} not found in schema")
    return spec


def default_value(field: FieldSpec, raw: str, row: int) -> Any:
    text = raw.strip()
    if field.kind == "enum" and field.enum is not None:
        try:
            return field.enum.value_for(text)
        except SchemaError as exc:
            raise DataError(f"row {row}: {field.name} default: {exc}") from exc
    if field.kind == "scalar":
        if field.scalar == "string":
            return text
        if field.scalar == "bool":
            return cell_bool(text, field.name, row)
        if field.scalar in {"float", "double"}:
            return cell_float(text, field.name, row)
        if field.scalar == "bytes":
            return text.encode("utf-8")
        return cell_int(text, field.name, row)
    raise DataError(f"row {row}: {field.name} default only supports scalar/enum")


def convert_scalar(field: FieldSpec, value: Any, row: int) -> Any:
    if field.kind == "enum" and field.enum is not None:
        try:
            return field.enum.value_for(value)
        except SchemaError as exc:
            raise DataError(f"row {row}: {field.name}: {exc}") from exc
    if field.kind != "scalar":
        raise DataError(f"row {row}: {field.name} is not scalar")
    if field.scalar == "string":
        return cell_text(value, field.name, row)
    if field.scalar == "bool":
        return cell_bool(value, field.name, row)
    if field.scalar in {"float", "double"}:
        return cell_float(value, field.name, row)
    if field.scalar == "bytes":
        return cell_text(value, field.name, row).encode("utf-8")
    return cell_int(value, field.name, row)


def assign_message(
    message: Any,
    descriptor: Any,
    spec: MessageSpec,
    values: Dict[str, Any],
    row: int,
) -> None:
    known = {f.name for f in spec.fields}
    unknown = [key for key in values if key not in known]
    if unknown:
        raise DataError(
            f"row {row}: unknown field(s) {', '.join(unknown)} for {spec.name}"
        )
    by_name = {f.name: f for f in spec.fields}
    for field_spec in sorted(spec.fields, key=lambda f: f.number):
        raw = values.get(field_spec.name)
        if is_blank(raw):
            defaults = field_spec.rules("default")
            if defaults:
                setattr(
                    message,
                    field_spec.name,
                    default_value(field_spec, defaults[0].args, row),
                )
            continue
        field = descriptor.fields_by_name.get(field_spec.name)
        if field is None:
            raise DataError(f"row {row}: descriptor missing {spec.name}.{field_spec.name}")
        assign_field(message, field, field_spec, raw, row)


def assign_field(
    message: Any,
    field: FieldDescriptor,
    spec: FieldSpec,
    value: Any,
    row: int,
) -> None:
    if spec.repeated:
        container = getattr(message, spec.name)
        items = parse_array(value, spec.name, row)
        if spec.kind == "message":
            nested = find_message_spec_for_field(spec)
            positional = sorted(nested.fields, key=lambda f: f.number)
            for index, item in enumerate(items, start=1):
                if is_blank(item):
                    continue
                entry = container.add()
                if isinstance(item, dict):
                    assign_message(entry, field.message_type, nested, item, row)
                elif isinstance(item, (list, tuple)):
                    if len(item) != len(positional):
                        raise DataError(
                            f"row {row}: {spec.name}[{index}] must have "
                            f"{len(positional)} elements"
                        )
                    entry_values = {
                        child.name: item[i] for i, child in enumerate(positional)
                    }
                    assign_message(entry, field.message_type, nested, entry_values, row)
                else:
                    raise DataError(
                        f"row {row}: {spec.name}[{index}] must be an object or array"
                    )
        else:
            for item in items:
                if is_blank(item):
                    continue
                container.append(convert_scalar(spec, item, row))
        return

    if spec.kind == "message":
        nested = find_message_spec_for_field(spec)
        obj = parse_object(value, spec.name, row)
        assign_message(getattr(message, spec.name), field.message_type, nested, obj, row)
        return

    setattr(message, spec.name, convert_scalar(spec, value, row))


_MESSAGE_SPECS: Dict[str, MessageSpec] = {}


def find_message_spec_for_field(spec: FieldSpec) -> MessageSpec:
    msg = _MESSAGE_SPECS.get(spec.message)
    if msg is None:
        raise DataError(f"message {spec.message!r} not found")
    return msg


def build_table(
    book: WorkbookData,
    schema: Schema,
    pool: descriptor_pool.DescriptorPool,
) -> LoadedTable:
    if book.meta.common:
        raise DataError(f"{book.path}: common workbook cannot be written as data")
    if not book.records:
        raise DataError(f"{book.path}: no data rows")
    cls = message_class(pool, book.meta.table)
    table = cls()
    table_descriptor = table.DESCRIPTOR
    if "version" in table_descriptor.fields_by_name:
        table.version = book.meta.version

    table_spec = find_message(schema, book.meta.table.rsplit(".", 1)[-1])
    data_field = table_descriptor.fields_by_name.get(book.meta.repeated)
    if data_field is None or not data_field.is_repeated:
        raise DataError(
            f"{book.path}: repeated field {book.meta.repeated!r} not found in "
            f"{book.meta.table}"
        )
    row_spec = find_message(schema, data_field.message_type.name)
    container = getattr(table, data_field.name)
    rows: List[LoadedRow] = []
    for number, record in book.records:
        entry = container.add()
        assign_message(entry, data_field.message_type, row_spec, record, number)
        rows.append(LoadedRow(number=number, raw=record, message=entry))
    return LoadedTable(
        path=book.path,
        meta=book.meta,
        spec=row_spec,
        rows=rows,
        message=table,
    )


def value_of(message: Any, field: FieldSpec) -> Any:
    try:
        return getattr(message, field.name)
    except AttributeError:
        return None


def has_message(message: Any, field: FieldSpec) -> bool:
    try:
        return message.HasField(field.name)
    except (ValueError, AttributeError):
        return value_of(message, field) is not None


def is_empty_value(value: Any) -> bool:
    if value is None:
        return True
    if isinstance(value, str):
        return value == ""
    if isinstance(value, (list, tuple)):
        return len(value) == 0
    if isinstance(value, bool):
        return False
    if isinstance(value, (int, float)):
        return value == 0
    return False


def field_by_name(spec: MessageSpec, name: str) -> Optional[FieldSpec]:
    for f in spec.fields:
        if f.name == name:
            return f
    return None


def enum_condition_value(field: FieldSpec, raw: str) -> Any:
    if field.kind == "enum" and field.enum is not None:
        return field.enum.value_for(raw)
    if field.kind == "scalar" and field.scalar == "bool":
        return raw.strip().lower() in {"1", "true", "yes", "y"}
    if field.kind == "scalar" and field.scalar in {"int32", "int64"}:
        return int(raw)
    return raw


def rule_when_matches(message: Any, spec: MessageSpec, condition: str) -> bool:
    if ":" in condition and "=" not in condition:
        name, raw = condition.split(":", 1)
    elif "=" in condition:
        name, raw = condition.split("=", 1)
    else:
        return True
    field = field_by_name(spec, name.strip())
    if field is None:
        return False
    expected = enum_condition_value(field, raw.strip())
    actual = value_of(message, field)
    return actual == expected


def compare_values(left: Any, right: Any) -> int:
    if isinstance(left, str) and isinstance(right, str):
        try:
            return (parse_rfc3339(left, "", 0) > parse_rfc3339(right, "", 0)) - (
                parse_rfc3339(left, "", 0) < parse_rfc3339(right, "", 0)
            )
        except DataError:
            pass
        try:
            l = parse_time(left, "", 0)
            r = parse_time(right, "", 0)
            return (l > r) - (l < r)
        except DataError:
            pass
    try:
        l = float(left)
        r = float(right)
        return (l > r) - (l < r)
    except (TypeError, ValueError):
        pass
    return (str(left) > str(right)) - (str(left) < str(right))


def validate_field_rules(
    message: Any,
    spec: MessageSpec,
    field: FieldSpec,
    value: Any,
    row: int,
    full_name: str,
) -> None:
    blank = is_blank_value(value)
    if field.kind == "enum" and field.enum is not None and not field.repeated and not blank:
        allowed = set(field.enum.values.values())
        if value not in allowed:
            raise DataError(
                f"row {row}: {full_name}.{field.name} value {value!r} not in "
                f"{sorted(allowed)}"
            )

    for rule in field.modifiers:
        name = rule.name
        args = rule.args
        if name in {
            "required",
            "optional",
            "string",
            "default",
            "number",
            "proto",
            "unique",
            "ops",
        }:
            continue
        if name == "min":
            if not field.repeated and not blank and value < float(args):
                raise DataError(f"row {row}: {full_name}.{field.name} must be >= {args}")
        elif name == "max":
            if not field.repeated and not blank and value > float(args):
                raise DataError(f"row {row}: {full_name}.{field.name} must be <= {args}")
        elif name == "len":
            if not blank:
                lo, hi = _range_args(args)
                if len(value) < lo or (hi is not None and len(value) > hi):
                    raise DataError(f"row {row}: {full_name}.{field.name} length out of range")
        elif name == "regex":
            if not blank and not re.search(args, str(value)):
                raise DataError(f"row {row}: {full_name}.{field.name} does not match {args}")
        elif name == "when":
            parts = [p.strip() for p in args.split(";") if p.strip()]
            if parts and rule_when_matches(message, spec, parts[0]):
                for action in parts[1:]:
                    _apply_when_action(
                        message, spec, field, value, row, full_name, action
                    )
        elif name == "ref":
            pass  # 跨表引用在 validate_table_refs 中统一处理
        elif name == "cycle":
            pass
        elif name == "atLeastOne":
            pass
        else:
            raise DataError(f"row {row}: unknown schema rule @{name}")


def _range_args(args: str) -> Tuple[int, Optional[int]]:
    if ".." in args:
        lo, hi = args.split("..", 1)
        return int(lo), int(hi)
    if "," in args:
        lo, hi = args.split(",", 1)
        return int(lo), int(hi) if hi.strip() else None
    return int(args), None


def _apply_when_action(
    message: Any,
    spec: MessageSpec,
    field: FieldSpec,
    value: Any,
    row: int,
    full_name: str,
    action: str,
) -> None:
    if action == "required":
        if field.repeated:
            if len(value) == 0:
                raise DataError(f"row {row}: {full_name}.{field.name} required")
        elif is_empty_value(value) or (field.kind == "message" and not has_message(message, field)):
            raise DataError(f"row {row}: {full_name}.{field.name} required")
    elif action.startswith("min="):
        threshold = float(action.split("=", 1)[1])
        values = value if field.repeated else [value]
        for item in values:
            if item < threshold:
                raise DataError(f"row {row}: {full_name}.{field.name} must be >= {threshold:g}")
    elif action.startswith("max="):
        threshold = float(action.split("=", 1)[1])
        values = value if field.repeated else [value]
        for item in values:
            if item > threshold:
                raise DataError(f"row {row}: {full_name}.{field.name} must be <= {threshold:g}")
    elif action.startswith("range="):
        lo, hi = _range_args(action.split("=", 1)[1])
        values = value if field.repeated else [value]
        for item in values:
            if item < lo or (hi is not None and item > hi):
                raise DataError(f"row {row}: {full_name}.{field.name} out of range {lo}..{hi}")
    elif action == "unique":
        values = value if field.repeated else [value]
        seen = set()
        for item in values:
            if item in seen:
                raise DataError(f"row {row}: {full_name}.{field.name} has duplicate value {item!r}")
            seen.add(item)
    elif action.startswith("gt="):
        other = field_by_name(spec, action.split("=", 1)[1].strip())
        if other is None:
            raise DataError(f"row {row}: unknown compare field in @when({action})")
        if value and value_of(message, other):
            if compare_values(value, value_of(message, other)) <= 0:
                raise DataError(
                    f"row {row}: {full_name}.{field.name} must be greater than {other.name}"
                )
    else:
        raise DataError(f"row {row}: unknown @when action {action!r}")


def validate_message(
    message: Any,
    spec: MessageSpec,
    row: int,
    full_name: str,
) -> None:
    for field in spec.fields:
        value = value_of(message, field)
        if field.repeated:
            if value is None:
                raise DataError(f"row {row}: {full_name}.{field.name} repeated field is None")
            validate_field_rules(message, spec, field, value, row, full_name)
            if field.kind == "message":
                nested = find_message_spec_for_field(field)
                for index, item in enumerate(value, start=1):
                    validate_required(item, nested, row, f"{full_name}.{field.name}[{index}]")
                    validate_message(item, nested, row, f"{full_name}.{field.name}[{index}]")
            else:
                if field.kind == "enum" and field.enum is not None:
                    allowed = set(field.enum.values.values())
                    for item in value:
                        if item not in allowed:
                            raise DataError(
                                f"row {row}: {full_name}.{field.name} value {item!r} "
                                f"not in {sorted(allowed)}"
                            )
        elif field.kind == "message":
            validate_field_rules(message, spec, field, value, row, full_name)
            if has_message(message, field):
                nested = find_message_spec_for_field(field)
                validate_required(value, nested, row, f"{full_name}.{field.name}")
                validate_message(value, nested, row, f"{full_name}.{field.name}")
        else:
            validate_field_rules(message, spec, field, value, row, full_name)


def is_blank_value(value: Any) -> bool:
    return value is None or (isinstance(value, str) and value == "")


def validate_required(message: Any, spec: MessageSpec, row: int, full_name: str) -> None:
    for field in spec.fields:
        if not field.required:
            continue
        value = value_of(message, field)
        if field.kind == "message":
            if not has_message(message, field):
                raise DataError(f"row {row}: {full_name}.{field.name} required")
        elif field.repeated:
            if len(value) == 0:
                raise DataError(f"row {row}: {full_name}.{field.name} required")
        elif is_blank_value(value):
            raise DataError(f"row {row}: {full_name}.{field.name} required")


def validate_table(
    table: LoadedTable,
    tables_by_short: Dict[str, LoadedTable],
) -> None:
    spec = find_message(_SCHEMA, table.spec.name)
    _validate_required_rows(table, spec)
    _validate_uniques(table, spec)
    _validate_at_least_one(table, spec)
    _validate_cycle(table, spec)
    for row in table.rows:
        validate_message(row.message, spec, row.number, spec.name)
        _validate_refs(row, spec, tables_by_short, table)


def _validate_required_rows(table: LoadedTable, spec: MessageSpec) -> None:
    for row in table.rows:
        validate_required(row.message, spec, row.number, spec.name)


def _validate_uniques(table: LoadedTable, spec: MessageSpec) -> None:
    for field in spec.fields:
        if not field.has_rule("unique"):
            continue
        seen = set()
        for row in table.rows:
            value = value_of(row.message, field)
            if isinstance(value, str) and value == "":
                continue
            if isinstance(value, (int, float)) and value == 0:
                continue
            if value in seen:
                raise DataError(
                    f"row {row.number}: duplicate {spec.name}.{field.name} {value!r}"
                )
            seen.add(value)


def _validate_at_least_one(table: LoadedTable, spec: MessageSpec) -> None:
    for field in spec.fields:
        for rule in field.rules("atLeastOne"):
            names = [x.strip() for x in rule.args.split(",") if x.strip()]
            for row in table.rows:
                values = []
                for name in names:
                    target = field_by_name(spec, name)
                    if target is not None:
                        values.append(value_of(row.message, target))
                if not any(not is_empty_value(v) for v in values):
                    raise DataError(
                        f"row {row.number}: one of {', '.join(names)} required"
                    )


def _validate_cycle(table: LoadedTable, spec: MessageSpec) -> None:
    for field in spec.fields:
        for rule in field.rules("cycle"):
            id_name = rule.args.strip()
            id_field = field_by_name(spec, id_name)
            if id_field is None:
                raise DataError(f"{spec.name}.{field.name}: @cycle target {id_name} not found")
            by_id = {value_of(row.message, id_field): row for row in table.rows}
            state: Dict[Any, int] = {}

            def visit(key: Any) -> None:
                current = state.get(key, 0)
                if current == 1:
                    raise DataError(f"{spec.name}: cycle at {key!r}")
                if current == 2:
                    return
                state[key] = 1
                row = by_id.get(key)
                if row is not None:
                    next_key = value_of(row.message, field)
                    if next_key not in (None, ""):
                        visit(next_key)
                state[key] = 2

            for key in by_id:
                visit(key)


def _validate_refs(
    row: LoadedRow,
    spec: MessageSpec,
    tables_by_short: Dict[str, LoadedTable],
    table: LoadedTable,
) -> None:
    for field in spec.fields:
        for rule in field.rules("ref"):
            parts = [p.strip() for p in rule.args.split(",", 1)]
            target = parts[0]
            if "." not in target:
                raise DataError(f"{spec.name}.{field.name}: @ref expects table.field")
            table_name, target_field = target.split(".", 1)
            target_table = tables_by_short.get(table_name)
            if target_table is None:
                raise DataError(f"{spec.name}.{field.name}: @ref table {table_name!r} not loaded")
            target_spec = find_message(_SCHEMA, target_table.spec.name)
            target_spec_field = field_by_name(target_spec, target_field)
            if target_spec_field is None:
                raise DataError(
                    f"{spec.name}.{field.name}: @ref field {target_field!r} not found"
                )
            allowed = {value_of(r.message, target_spec_field) for r in target_table.rows}
            condition = ""
            if len(parts) > 1 and parts[1].startswith("when="):
                condition = parts[1].split("=", 1)[1]
            values = value_of(row.message, field)
            if field.repeated:
                items = list(values)
            else:
                items = [values]
            for item in items:
                if is_empty_value(item):
                    continue
                if isinstance(item, (int, float)) and item == 0:
                    continue
                if condition and field.kind == "message":
                    nested = find_message_spec_for_field(field)
                    if not rule_when_matches(item, nested, condition):
                        continue
                key = item
                if field.kind == "message":
                    nested = find_message_spec_for_field(field)
                    key_field = field_by_name(nested, target_field)
                    key = value_of(item, key_field) if key_field else item
                if key not in allowed:
                    raise DataError(
                        f"row {row.number}: {spec.name}.{field.name} {key!r} "
                        f"not found in {table_name}.{target_field}"
                    )


_SCHEMA: Schema = Schema(package="mgame.data", messages={}, tables=[])


def write_table(path: Path, table: Any) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    tmp = path.with_name(path.name + ".tmp")
    tmp.write_bytes(table.SerializeToString())
    tmp.replace(path)
    print(f"wrote {path} ({path.stat().st_size} bytes)")


def write_text(path: Path, content: str) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    tmp = path.with_name(path.name + ".tmp")
    tmp.write_text(content, encoding="utf-8")
    tmp.replace(path)
    print(f"wrote {path}")


def write_schema(
    schema: Schema,
    proto_dir: Path,
    json_path: Optional[Path],
    go_path: Optional[Path],
    loaders_path: Optional[Path],
    validators_path: Optional[Path],
    dataconfig_path: Optional[Path],
    go_package: str = "github.com/zhenhuasu/mgame/gamedata/pb;pb",
    go_data_package: str = "gamedata",
    go_pb_import: str = "github.com/zhenhuasu/mgame/gamedata/pb",
) -> None:
    proto_dir.mkdir(parents=True, exist_ok=True)
    for name, content in generate_proto_files(schema, go_package).items():
        path = proto_dir / name
        path.parent.mkdir(parents=True, exist_ok=True)
        tmp = path.with_name(path.name + ".tmp")
        tmp.write_text(content, encoding="utf-8")
        tmp.replace(path)
        print(f"wrote {path}")
    if json_path is not None:
        json_path.parent.mkdir(parents=True, exist_ok=True)
        tmp = json_path.with_name(json_path.name + ".tmp")
        tmp.write_text(schema.to_json() + "\n", encoding="utf-8")
        tmp.replace(json_path)
        print(f"wrote {json_path}")
    if go_path is not None:
        write_text(go_path, generate_go_schema(schema, go_data_package))
    if loaders_path is not None:
        write_text(loaders_path, generate_go_loaders(schema, go_data_package, go_pb_import))
    if validators_path is not None:
        write_text(validators_path, generate_go_validators(schema, go_data_package, go_pb_import))
    if dataconfig_path is not None:
        write_text(dataconfig_path, generate_go_dataconfig(schema, go_data_package, go_pb_import))


def run_emit_proto(
    excel_dir: Path,
    proto_dir: Path,
    json_path: Optional[Path],
    go_path: Optional[Path],
    loaders_path: Optional[Path],
    validators_path: Optional[Path],
    dataconfig_path: Optional[Path],
    group: Optional[str] = None,
    go_package: str = "github.com/zhenhuasu/mgame/gamedata/pb;pb",
    go_data_package: str = "gamedata",
    go_pb_import: str = "github.com/zhenhuasu/mgame/gamedata/pb",
) -> None:
    schema, _ = load_schema(excel_dir, group)
    write_schema(
        schema,
        proto_dir,
        json_path,
        go_path,
        loaders_path,
        validators_path,
        dataconfig_path,
        go_package,
        go_data_package,
        go_pb_import,
    )


def run_generate(
    excel_dir: Path,
    descriptor: Path,
    out_dir: Path,
    group: Optional[str] = None,
) -> None:
    global _SCHEMA
    schema, workbooks = load_schema(excel_dir, group)
    _SCHEMA = schema
    _MESSAGE_SPECS.clear()
    _MESSAGE_SPECS.update(schema.messages)
    pool = load_descriptor_pool(descriptor)
    tables: List[LoadedTable] = []
    outputs = set()
    for book in workbooks:
        if book.meta.common:
            continue
        table = build_table(book, schema, pool)
        if any(t.meta.table == table.meta.table for t in tables):
            raise DataError(f"duplicate table {table.meta.table!r}")
        output = out_dir / table.meta.output
        if output in outputs:
            raise DataError(f"duplicate output {output}")
        outputs.add(output)
        tables.append(table)
    tables_by_short = {t.meta.table.rsplit(".", 1)[-1]: t for t in tables}
    tables_by_short.update({t.meta.table: t for t in tables})
    # 常见短名：items/tasks/activities/payments
    for t in tables:
        short = t.meta.table.rsplit(".", 1)[-1].lower()
        if short.endswith("table"):
            short = short[:-5]
        tables_by_short.setdefault(short, t)
        if short.endswith("s"):
            tables_by_short.setdefault(short + "es", t)
        else:
            tables_by_short.setdefault(short + "s", t)

    for table in tables:
        validate_table(table, tables_by_short)
    for table in tables:
        write_table(out_dir / table.meta.output, table.message)
    summary = " ".join(f"{Path(t.meta.output).stem}={len(t.rows)}" for t in tables)
    print(f"generated {summary}")


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--excel-dir", default="data/excel")
    parser.add_argument("--emit-proto-dir", type=Path, help="按表生成多个 .proto")
    parser.add_argument("--schema-json", type=Path, help="同时输出 schema.json")
    parser.add_argument("--go-schema", type=Path, help="同时输出 Go schema JSON 常量")
    parser.add_argument("--go-loaders", type=Path, help="输出按表生成的 Load 函数")
    parser.add_argument("--go-validators", type=Path, help="输出按表生成的 Validate 函数")
    parser.add_argument("--go-data", type=Path, help="输出 DataConfig 与 LoadAll")
    parser.add_argument("--descriptor", type=Path, help="按 descriptor 生成数据 pb")
    parser.add_argument("--out-dir", type=Path, default=Path("data/generated"))
    parser.add_argument("--group", help="只处理 __meta__ group=... 的表；默认全部")
    parser.add_argument("--go-package", default="github.com/zhenhuasu/mgame/gamedata/pb;pb", help="proto go_package")
    parser.add_argument("--go-data-package", default="gamedata", help="生成的 Go 数据包名")
    parser.add_argument("--go-pb-import", default="github.com/zhenhuasu/mgame/gamedata/pb", help="生成的 Go 数据包引用的 pb 路径")
    args = parser.parse_args()

    try:
        if args.emit_proto_dir is not None:
            run_emit_proto(
                Path(args.excel_dir),
                args.emit_proto_dir,
                args.schema_json,
                args.go_schema,
                args.go_loaders,
                args.go_validators,
                args.go_data,
                args.group,
                args.go_package,
                args.go_data_package,
                args.go_pb_import,
            )
        if args.descriptor is not None:
            run_generate(Path(args.excel_dir), args.descriptor, args.out_dir, args.group)
        if args.emit_proto_dir is None and args.descriptor is None:
            parser.error("one of --emit-proto-dir or --descriptor is required")
    except (DataError, SchemaError) as exc:
        print(f"error: {exc}", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
