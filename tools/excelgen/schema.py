#!/usr/bin/env python3
"""Excel schema 行 DSL 的解析、编译与 protobuf 生成。

schema 行是字段名下一行的单元格，例如：

    int64!@unique@min(1)
    {REWARD_ITEM,REWARD_CURRENCY}
    {"type":{fixed,weekly_range}@string,"start_at":string}

本模块只负责 DSL 与 schema 模型，不读取具体数据。
"""

from __future__ import annotations

import json
import re
from dataclasses import dataclass, field
from typing import Any, Dict, List, Optional, Tuple, Union

SCALARS = {
    "int32": "int32",
    "int64": "int64",
    "float": "float",
    "double": "double",
    "string": "string",
    "bool": "bool",
    "bytes": "bytes",
}

PROTO_PREFIX = "mgame.data"
GO_PACKAGE = "github.com/zhenhuasu/mgame/gamedata/pb;pb"
GO_DATA_PACKAGE = "gamedata"
GO_PB_IMPORT = "github.com/zhenhuasu/mgame/gamedata/pb"
COMMON_PROTO = "common.proto"
IDENT_RE = re.compile(r"[A-Za-z_][A-Za-z0-9_.]*")
FIELD_RE = re.compile(r"^[A-Za-z_][A-Za-z0-9_]*$")


class SchemaError(Exception):
    """schema 行不合法。"""


@dataclass
class Modifier:
    name: str
    args: str = ""


@dataclass
class EnumSet:
    """字段级枚举。

    默认生成 int32，值为 1..N；加 @string 后底层为 string，值就是枚举名。
    """

    items: List[Tuple[str, Optional[int]]]
    string_backed: bool = False
    values: Dict[str, Union[int, str]] = field(default_factory=dict)

    def finalize(self, string_backed: bool) -> None:
        self.string_backed = string_backed
        self.values = {}
        if string_backed:
            for name, explicit in self.items:
                if explicit is not None:
                    raise SchemaError(
                        f"enum {name!r}: =N is only valid for int-backed enums"
                    )
                self.values[name] = name
            return

        next_value = 1
        for name, explicit in self.items:
            if explicit is None:
                value = next_value
            else:
                value = explicit
            if value <= 0:
                raise SchemaError(f"enum {name!r}: value must be > 0")
            if name in self.values:
                raise SchemaError(f"duplicate enum name {name!r}")
            if value in self.values.values():
                raise SchemaError(f"duplicate enum value {value}")
            self.values[name] = value
            next_value = max(next_value, value + 1)

    def value_for(self, raw: Any) -> Union[int, str]:
        """把 Excel 中的名字/数字转换成底层值。"""

        if self.string_backed:
            if isinstance(raw, str):
                text = raw.strip()
                if text in self.values:
                    return text
                if text.isdigit():
                    number = int(text)
                    for name, value in self.values.items():
                        if value == name and _implicit_number(name, self.items) == number:
                            return name
                raise SchemaError(f"enum value {raw!r} not in {list(self.values)}")
            number = int(raw)
            for name, value in self.values.items():
                if _implicit_number(name, self.items) == number:
                    return name
            raise SchemaError(f"enum number {number} not in {list(self.values)}")

        if isinstance(raw, str):
            text = raw.strip()
            if text in self.values:
                return int(self.values[text])
            try:
                return int(text)
            except ValueError as exc:
                raise SchemaError(f"enum value {raw!r} not in {list(self.values)}") from exc
        return int(raw)

    def name_for(self, value: Union[int, str]) -> str:
        for name, val in self.values.items():
            if val == value:
                return name
        return str(value)


def _implicit_number(name: str, items: List[Tuple[str, Optional[int]]]) -> Optional[int]:
    next_value = 1
    for item_name, explicit in items:
        value = next_value if explicit is None else explicit
        if item_name == name:
            return value
        next_value = max(next_value, value + 1)
    return None


@dataclass
class TypeExpr:
    kind: str  # scalar / ref / list / object / enum
    name: str = ""
    elem: Optional["TypeExpr"] = None
    fields: List[Tuple[str, "TypeExpr"]] = field(default_factory=list)
    enum: Optional[EnumSet] = None
    modifiers: List[Modifier] = field(default_factory=list)


class Parser:
    def __init__(self, text: str) -> None:
        self.text = text or ""
        self.i = 0
        self.n = len(self.text)

    def error(self, message: str) -> SchemaError:
        return SchemaError(f"{message} at offset {self.i} in {self.text!r}")

    def skip(self) -> None:
        while self.i < self.n and self.text[self.i].isspace():
            self.i += 1

    def peek(self) -> str:
        return self.text[self.i] if self.i < self.n else ""

    def consume(self, ch: str) -> None:
        if self.peek() != ch:
            raise self.error(f"expected {ch!r}, got {self.peek()!r}")
        self.i += 1

    def parse(self) -> TypeExpr:
        expr = self.parse_type()
        self.skip()
        if self.i != self.n:
            raise self.error(f"unexpected trailing text {self.text[self.i:]!r}")
        return expr

    def parse_type(self) -> TypeExpr:
        self.skip()
        ch = self.peek()
        if ch == "":
            raise self.error("expected type")
        if ch == "[":
            self.i += 1
            inner = self.parse_type()
            self.skip()
            self.consume("]")
            expr = TypeExpr(kind="list", elem=inner)
        elif ch == "{":
            expr = self.parse_braces()
        else:
            name = self.parse_name()
            expr = TypeExpr(kind="ref", name=name)

        self.parse_modifiers(expr)
        if expr.kind == "enum" and expr.enum is not None:
            expr.enum.finalize(any(m.name == "string" for m in expr.modifiers))
        return expr

    def parse_name(self) -> str:
        self.skip()
        ch = self.peek()
        if ch in ('"', "'"):
            return self.parse_string(ch)
        match = IDENT_RE.match(self.text, self.i)
        if not match:
            raise self.error("expected name")
        self.i = match.end()
        return match.group(0)

    def parse_string(self, quote: str) -> str:
        self.consume(quote)
        out: List[str] = []
        while self.i < self.n:
            ch = self.text[self.i]
            self.i += 1
            if ch == quote:
                return "".join(out)
            if ch == "\\" and self.i < self.n:
                out.append(self.text[self.i])
                self.i += 1
                continue
            out.append(ch)
        raise self.error("unterminated string")

    def parse_braces(self) -> TypeExpr:
        self.consume("{")
        self.skip()
        if self.peek() == "}":
            self.i += 1
            return TypeExpr(kind="object")
        start = self.i
        try:
            first = self.parse_name()
            self.skip()
            if self.peek() == ":":
                self.i = start
                return self.parse_object()
        except SchemaError:
            pass
        self.i = start
        return self.parse_enum()

    def parse_object(self) -> TypeExpr:
        fields: List[Tuple[str, TypeExpr]] = []
        while True:
            key = self.parse_name()
            self.skip()
            self.consume(":")
            value = self.parse_type()
            fields.append((key, value))
            self.skip()
            if self.peek() == ",":
                self.i += 1
                self.skip()
                continue
            self.consume("}")
            break
        return TypeExpr(kind="object", fields=fields)

    def parse_enum(self) -> TypeExpr:
        items: List[Tuple[str, Optional[int]]] = []
        while True:
            name = self.parse_name()
            self.skip()
            explicit: Optional[int] = None
            if self.peek() == "=":
                self.i += 1
                self.skip()
                sign = 1
                if self.peek() == "-":
                    sign = -1
                    self.i += 1
                match = re.match(r"[0-9]+", self.text[self.i :])
                if not match:
                    raise self.error("expected enum number")
                explicit = sign * int(match.group(0))
                self.i += len(match.group(0))
            items.append((name, explicit))
            self.skip()
            if self.peek() == ",":
                self.i += 1
                self.skip()
                continue
            self.consume("}")
            break
        return TypeExpr(kind="enum", enum=EnumSet(items=items))

    def parse_modifiers(self, expr: TypeExpr) -> None:
        while True:
            self.skip()
            ch = self.peek()
            if ch == "!":
                self.i += 1
                expr.modifiers.append(Modifier("required"))
            elif ch == "?":
                self.i += 1
                expr.modifiers.append(Modifier("optional"))
            elif ch == "@":
                self.i += 1
                name = self.parse_name()
                self.skip()
                args = ""
                if self.peek() == "(":
                    args = self.parse_args()
                expr.modifiers.append(Modifier(name, args))
            else:
                break

    def parse_args(self) -> str:
        self.consume("(")
        start = self.i
        depth = 1
        quote = ""
        while self.i < self.n:
            ch = self.text[self.i]
            if quote:
                if ch == "\\":
                    self.i += 2
                    continue
                if ch == quote:
                    quote = ""
            else:
                if ch in ('"', "'"):
                    quote = ch
                elif ch == "(":
                    depth += 1
                elif ch == ")":
                    depth -= 1
                    if depth == 0:
                        args = self.text[start : self.i]
                        self.i += 1
                        return args
            self.i += 1
        raise self.error("unterminated modifier arguments")


@dataclass
class TableMeta:
    table: str
    output: str
    repeated: str
    version: int = 1
    row: str = ""
    common: bool = False
    package: str = PROTO_PREFIX
    proto: str = ""
    api: str = ""
    group: str = "gamedata"


@dataclass
class FieldSpec:
    name: str
    number: int
    kind: str  # scalar / message / enum
    scalar: str = ""
    message: str = ""
    repeated: bool = False
    enum: Optional[EnumSet] = None
    required: bool = False
    modifiers: List[Modifier] = field(default_factory=list)

    def rules(self, name: str) -> List[Modifier]:
        return [m for m in self.modifiers if m.name == name]

    def has_rule(self, name: str) -> bool:
        return any(m.name == name for m in self.modifiers)


@dataclass
class MessageSpec:
    name: str
    fields: List[FieldSpec]
    file: str = COMMON_PROTO


@dataclass
class TableSpec:
    meta: TableMeta
    row_message: str
    table_message: str
    proto_file: str = COMMON_PROTO


@dataclass
class Schema:
    package: str
    messages: Dict[str, MessageSpec]
    tables: List[TableSpec]

    def to_dict(self) -> Dict[str, Any]:
        messages: Dict[str, Any] = {}
        for name, msg in self.messages.items():
            fields = []
            for f in msg.fields:
                item: Dict[str, Any] = {
                    "name": f.name,
                    "number": f.number,
                    "kind": f.kind,
                    "repeated": f.repeated,
                    "required": f.required,
                    "rules": [{"name": m.name, "args": m.args} for m in f.modifiers],
                }
                if f.kind == "scalar":
                    item["scalar"] = f.scalar
                elif f.kind == "message":
                    item["message"] = f.message
                elif f.kind == "enum" and f.enum is not None:
                    item["enum"] = {
                        "string": f.enum.string_backed,
                        "values": f.enum.values,
                    }
                fields.append(item)
            messages[name] = {"fields": fields}
        return {
            "package": self.package,
            "messages": messages,
            "tables": [
                {
                    "table": t.meta.table,
                    "row": t.row_message,
                    "table_message": t.table_message,
                    "repeated": t.meta.repeated,
                    "output": t.meta.output,
                    "version": t.meta.version,
                }
                for t in self.tables
            ],
        }

    def to_json(self) -> str:
        return json.dumps(self.to_dict(), ensure_ascii=False, indent=2, sort_keys=True)


class Compiler:
    def __init__(self, package: str = PROTO_PREFIX) -> None:
        self.package = package
        self.messages: Dict[str, MessageSpec] = {}
        self.tables: List[TableSpec] = []

    def schema(self) -> Schema:
        return Schema(package=self.package, messages=self.messages, tables=self.tables)

    def add_common(self, name: str, expr: TypeExpr) -> None:
        if expr.kind != "object":
            raise SchemaError(f"common {name!r}: schema must be an object")
        owner = _modifier_str(expr.modifiers, "file") or COMMON_PROTO
        self._ensure_message(name, expr, name, owner)

    def add_table(
        self,
        meta: TableMeta,
        headers: List[str],
        cells: List[str],
    ) -> None:
        row_name = meta.row or _derive_row_name(meta.table)
        proto_file = _resolve_proto_file(meta)
        self._ensure_message_name_free(row_name)
        fields: List[FieldSpec] = []
        used_numbers: Dict[int, str] = {}
        for index, (header, cell) in enumerate(zip(headers, cells), start=1):
            header = (header or "").strip()
            cell = (cell or "").strip()
            if header == "":
                if cell:
                    raise SchemaError(f"{meta.table}: schema without column at position {index}")
                continue
            if not FIELD_RE.match(header):
                raise SchemaError(f"{meta.table}: invalid field name {header!r}")
            if cell == "":
                raise SchemaError(f"{meta.table}.{header}: schema required")
            expr = Parser(cell).parse()
            spec = self._field(header, index, expr, row_name, proto_file)
            if spec.number in used_numbers:
                raise SchemaError(
                    f"{meta.table}: field number {spec.number} used by "
                    f"{used_numbers[spec.number]} and {header}"
                )
            used_numbers[spec.number] = header
            fields.append(spec)
        if not fields:
            raise SchemaError(f"{meta.table}: no fields")
        self.messages[row_name] = MessageSpec(name=row_name, fields=fields, file=proto_file)

        repeated = meta.repeated or _derive_repeated(row_name)
        if not FIELD_RE.match(repeated):
            raise SchemaError(f"{meta.table}: invalid repeated field {repeated!r}")
        table_name = meta.table.rsplit(".", 1)[-1]
        if table_name in self.messages:
            raise SchemaError(f"duplicate message {table_name}")
        table_fields = [
            FieldSpec(
                name="version",
                number=1,
                kind="scalar",
                scalar="int32",
                required=False,
                modifiers=[],
            ),
            FieldSpec(
                name=repeated,
                number=2,
                kind="message",
                message=row_name,
                repeated=True,
                required=False,
                modifiers=[],
            ),
        ]
        self.messages[table_name] = MessageSpec(name=table_name, fields=table_fields, file=proto_file)
        self.tables.append(
            TableSpec(
                meta=meta,
                row_message=row_name,
                table_message=table_name,
                proto_file=proto_file,
            )
        )

    def _ensure_message(
        self, name: str, expr: TypeExpr, parent: str, owner: str
    ) -> None:
        self._ensure_message_name_free(name)
        fields: List[FieldSpec] = []
        used_numbers: Dict[int, str] = {}
        for index, (key, value) in enumerate(expr.fields, start=1):
            if not FIELD_RE.match(key):
                raise SchemaError(f"{parent}.{key}: invalid field name")
            spec = self._field(key, index, value, name, owner)
            if spec.number in used_numbers:
                raise SchemaError(
                    f"{parent}: field number {spec.number} used by "
                    f"{used_numbers[spec.number]} and {key}"
                )
            used_numbers[spec.number] = key
            fields.append(spec)
        if not fields:
            raise SchemaError(f"{parent}: message has no fields")
        self.messages[name] = MessageSpec(name=name, fields=fields, file=owner)

    def _ensure_message_name_free(self, name: str) -> None:
        if name in self.messages:
            raise SchemaError(f"duplicate message {name}")

    def _field(
        self,
        name: str,
        number: int,
        expr: TypeExpr,
        parent: str,
        owner: str,
    ) -> FieldSpec:
        repeated = expr.kind == "list"
        inner = expr.elem if repeated else expr
        if inner is None:
            raise SchemaError(f"{parent}.{name}: missing element type")
        if inner.kind == "list":
            raise SchemaError(f"{parent}.{name}: nested arrays are not supported")

        modifiers = list(expr.modifiers)
        if repeated:
            # list 表达式与元素类型各自可带修饰符；非 repeated 时二者是同一对象。
            modifiers.extend(inner.modifiers)

        number_override = _modifier_int(modifiers, "number")
        if number_override is not None:
            number = number_override
        if number <= 0:
            raise SchemaError(f"{parent}.{name}: field number must be > 0")

        required = any(m.name == "required" for m in modifiers)
        common = dict(
            name=name,
            number=number,
            repeated=repeated,
            required=required,
            modifiers=modifiers,
        )
        if inner.kind == "enum":
            return FieldSpec(kind="enum", enum=inner.enum, **common)
        if inner.kind == "object":
            child_name = parent + _camel(name)
            self._ensure_message(child_name, inner, parent, owner)
            return FieldSpec(kind="message", message=child_name, **common)
        if inner.kind != "ref":
            raise SchemaError(f"{parent}.{name}: unsupported type {inner.kind}")
        if inner.name in SCALARS:
            return FieldSpec(kind="scalar", scalar=SCALARS[inner.name], **common)
        if inner.name not in self.messages:
            raise SchemaError(f"{parent}.{name}: unknown type {inner.name!r}")
        return FieldSpec(kind="message", message=inner.name, **common)


def _modifier_str(modifiers: List[Modifier], name: str) -> str:
    for m in modifiers:
        if m.name == name:
            return m.args.strip()
    return ""


def _modifier_int(modifiers: List[Modifier], name: str) -> Optional[int]:
    for m in modifiers:
        if m.name == name:
            try:
                return int(m.args.strip())
            except ValueError as exc:
                raise SchemaError(f"@{name} expects an integer") from exc
    return None


def _resolve_proto_file(meta: TableMeta) -> str:
    if meta.proto:
        return meta.proto
    name = meta.output.rsplit("/", 1)[-1].rsplit("\\", 1)[-1]
    if name.endswith(".pb"):
        name = name[:-3]
    return f"{name}.proto"


def _derive_row_name(table: str) -> str:
    name = table.rsplit(".", 1)[-1]
    if name.endswith("Table") and len(name) > 5:
        return name[:-5]
    return name


def _derive_repeated(row_name: str) -> str:
    lower = row_name.lower()
    if lower.endswith("s"):
        return lower + "es"
    if lower.endswith("y"):
        return lower[:-1] + "ies"
    return lower + "s"


def _camel(name: str) -> str:
    return "".join(part.capitalize() for part in name.split("_") if part)


def _output_stem(output: str) -> str:
    name = output.rsplit("/", 1)[-1].rsplit("\\", 1)[-1]
    if name.endswith(".pb"):
        name = name[:-3]
    return name


def _table_api(table: TableSpec) -> str:
    if table.meta.api:
        return table.meta.api.strip()
    return _camel(_output_stem(table.meta.output))


def compile_schema(
    package: str,
    common: List[Tuple[str, str]],
    tables: List[Tuple[TableMeta, List[str], List[str]]],
) -> Schema:
    compiler = Compiler(package=package)
    for name, cell in common:
        compiler.add_common(name, Parser(cell).parse())
    for meta, headers, cells in tables:
        compiler.add_table(meta, headers, cells)
    return compiler.schema()


def generate_proto_files(schema: Schema, go_package: str = GO_PACKAGE) -> Dict[str, str]:
    """按 message 归属拆分生成 proto，返回 {文件名: 内容}。"""

    groups: Dict[str, List[str]] = {}
    for name, msg in schema.messages.items():
        groups.setdefault(msg.file, []).append(name)
    return {
        file_name: _generate_proto(schema, names, _proto_imports(schema, names, file_name), go_package)
        for file_name, names in groups.items()
    }


def generate_proto(schema: Schema, go_package: str = GO_PACKAGE) -> str:
    """兼容单文件生成（不用于新流水线）。"""

    names = list(schema.messages)
    return _generate_proto(schema, names, [], go_package)


def _proto_imports(schema: Schema, names: List[str], current: str) -> List[str]:
    imports = set()
    for name in names:
        for f in schema.messages[name].fields:
            if f.kind != "message":
                continue
            owner = schema.messages[f.message].file
            if owner != current:
                imports.add(owner)
    return sorted(imports)


def _generate_proto(schema: Schema, names: List[str], imports: List[str], go_package: str = GO_PACKAGE) -> str:
    lines = [
        'syntax = "proto3";',
        "",
        f"package {schema.package};",
        "",
        f'option go_package = "{go_package}";',
        "",
    ]
    for item in imports:
        lines.append(f'import "{item}";')
    if imports:
        lines.append("")
    for name in names:
        msg = schema.messages[name]
        lines.append(f"message {name} {{")
        for f in msg.fields:
            field_type = _proto_type(f)
            lines.append(f"  {field_type} {f.name} = {f.number};")
        lines.append("}")
        lines.append("")
    return "\n".join(lines).rstrip() + "\n"


def _proto_type(field: FieldSpec) -> str:
    if field.kind == "scalar":
        base = field.scalar
    elif field.kind == "message":
        base = field.message
    elif field.kind == "enum":
        base = "string" if field.enum and field.enum.string_backed else "int32"
    else:
        raise SchemaError(f"{field.name}: unsupported field kind {field.kind}")
    return ("repeated " if field.repeated else "") + base


def _enum_ops(field: FieldSpec) -> Dict[str, str]:
    ops = field.rules("ops")
    if not ops:
        return {}
    out: Dict[str, str] = {}
    for item in ops[0].args.split(","):
        item = item.strip()
        if not item:
            continue
        if "=" not in item:
            raise SchemaError(f"{field.name}: @ops expects NAME=OP")
        name, op = item.split("=", 1)
        name = name.strip()
        op = op.strip()
        if name not in field.enum.values:
            raise SchemaError(f"{field.name}: @ops unknown enum {name!r}")
        if op in out.values():
            raise SchemaError(f"{field.name}: duplicate @ops target {op!r}")
        out[name] = op
    return out


def _enum_suffixes(field: FieldSpec) -> Dict[str, str]:
    ops = _enum_ops(field)
    out: Dict[str, str] = {}
    seen: set[str] = set()
    for name in field.enum.values:
        raw = ops.get(name, name)
        suffix = _camel(raw)
        if not FIELD_RE.match(suffix):
            raise SchemaError(f"{field.name}: invalid enum constant suffix {raw!r}")
        if suffix in seen:
            raise SchemaError(f"{field.name}: duplicate enum constant suffix {suffix!r}")
        seen.add(suffix)
        out[name] = suffix
    return out


def _generate_enum(msg: MessageSpec, field: FieldSpec) -> str:
    type_name = msg.name + _camel(field.name)
    backing = "string" if field.enum.string_backed else "int32"
    suffixes = _enum_suffixes(field)
    lines = [f"type {type_name} {backing}", "", "const ("]
    for name, value in field.enum.values.items():
        const = type_name + suffixes[name]
        literal = json.dumps(value, ensure_ascii=False) if field.enum.string_backed else str(int(value))
        lines.append(f"\t{const} {type_name} = {literal}")
    lines.append(")")
    lines.append("")
    lines.append(f"func {type_name}From(v {backing}) ({type_name}, bool) {{")
    lines.append("\tswitch v {")
    for name, value in field.enum.values.items():
        const = type_name + suffixes[name]
        literal = json.dumps(value, ensure_ascii=False) if field.enum.string_backed else str(int(value))
        lines.append(f"\tcase {literal}:")
        lines.append(f"\t\treturn {const}, true")
    zero = '""' if field.enum.string_backed else "0"
    lines.append("\t}")
    lines.append(f"\treturn {zero}, false")
    lines.append("}")
    lines.append("")
    lines.append(f"func (v {type_name}) Valid() bool {{")
    convert = "string(v)" if field.enum.string_backed else "int32(v)"
    lines.append(f"\t_, ok := {type_name}From({convert})")
    lines.append("\treturn ok")
    lines.append("}")
    lines.append("")
    lines.append(f"func (v {type_name}) String() string {{")
    lines.append("\tswitch v {")
    ops = _enum_ops(field)
    for name, value in field.enum.values.items():
        const = type_name + suffixes[name]
        op = ops.get(name, name)
        lines.append(f"\tcase {const}:")
        lines.append(f"\t\treturn {json.dumps(op, ensure_ascii=False)}")
    lines.append("\t}")
    lines.append('\treturn ""')
    lines.append("}")
    lines.append("")
    return "\n".join(lines)


def generate_go_loaders(schema: Schema, package: str = GO_DATA_PACKAGE, pb_import: str = GO_PB_IMPORT) -> str:
    parts = [
        "// Code generated by tools/excelgen/gen.sh; DO NOT EDIT.",
        f"package {package}",
        "",
        "import (",
        '\t"fmt"',
        "",
        f'\t"{pb_import}"',
        ")",
        "",
    ]
    seen = set()
    for table in schema.tables:
        api = _table_api(table)
        if not FIELD_RE.match(api):
            raise SchemaError(f"{table.meta.table}: invalid api name {api!r}")
        if api in seen:
            raise SchemaError(f"duplicate loader name Load{api}")
        seen.add(api)
        stem = _output_stem(table.meta.output)
        parts.extend([
            f"func Load{api}(path string) (*pb.{table.table_message}, error) {{",
            f"\ttable := &pb.{table.table_message}{{}}",
            "\tif err := load(path, table); err != nil {",
            f'\t\treturn nil, fmt.Errorf("load {stem} %s: %w", path, err)',
            "\t}",
            "\treturn table, nil",
            "}",
            "",
        ])
    return "\n".join(parts).rstrip() + "\n"


def generate_go_validators(schema: Schema, package: str = GO_DATA_PACKAGE, pb_import: str = GO_PB_IMPORT) -> str:
    parts = [
        "// Code generated by tools/excelgen/gen.sh; DO NOT EDIT.",
        f"package {package}",
        "",
        f'import "{pb_import}"',
        "",
    ]
    seen = set()
    for table in schema.tables:
        api = _table_api(table)
        if not FIELD_RE.match(api):
            raise SchemaError(f"{table.meta.table}: invalid api name {api!r}")
        if api in seen:
            raise SchemaError(f"duplicate validator name Validate{api}")
        seen.add(api)
        parts.extend([
            f"func Validate{api}(table *pb.{table.table_message}) error {{",
            f'\treturn ValidateTable("{table.meta.table}", table)',
            "}",
            "",
        ])
    return "\n".join(parts).rstrip() + "\n"


def generate_go_dataconfig(schema: Schema, package: str = GO_DATA_PACKAGE, pb_import: str = GO_PB_IMPORT) -> str:
    """生成统一的只读数据配置与 LoadAll。"""

    parts = [
        "// Code generated by tools/excelgen/gen.sh; DO NOT EDIT.",
        f"package {package}",
        "",
        "import (",
        '\t"fmt"',
        '\t"path/filepath"',
        "",
        f'\t"{pb_import}"',
        ")",
        "",
        "type DataConfig struct {",
    ]
    for table in schema.tables:
        field = _camel(_table_api(table))
        parts.append(f"\t{field} ReadOnlyTable[*pb.{table.row_message}]")
    parts.extend(["}", "", "func LoadAll(dir string) (*DataConfig, error) {", '\tif dir == "" {', '\t\tdir = "data/generated"', "\t}", ""])

    for table in schema.tables:
        api = _table_api(table)
        var = api.lower()
        file = _output_stem(table.meta.output) + ".pb"
        parts.extend([
            f"\t{var}, err := Load{api}(filepath.Join(dir, {json.dumps(file)}))",
            "\tif err != nil {",
            f'\t\treturn nil, fmt.Errorf("load {file}: %w", err)',
            "\t}",
            f"\tif err := Validate{api}({var}); err != nil {{",
            f'\t\treturn nil, fmt.Errorf("validate {file}: %w", err)',
            "\t}",
            "",
        ])

    by_api = {_table_api(table): table for table in schema.tables}
    if "Tasks" in by_api and "Items" in by_api:
        parts.extend([
            "\tif err := ValidateTaskItems(items, tasks); err != nil {",
            '\t\treturn nil, fmt.Errorf("validate task items: %w", err)',
            "\t}",
            "",
        ])
    if "Payments" in by_api and "Items" in by_api:
        parts.extend([
            "\tif err := ValidatePaymentItems(items, payments); err != nil {",
            '\t\treturn nil, fmt.Errorf("validate payment items: %w", err)',
            "\t}",
            "",
        ])

    parts.extend(["\treturn &DataConfig{"])
    for table in schema.tables:
        api = _table_api(table)
        var = api.lower()
        spec = schema.messages[table.row_message]
        id_name = _camel(spec.fields[0].name) if spec.fields else "Id"
        parts.append(
            f"\t\t{_camel(api)}: newReadOnlyTable({var}.{_camel(table.meta.repeated)}, "
            f"func(v *pb.{table.row_message}) int64 {{ return v.{id_name} }}),"
        )
    parts.extend(["\t}, nil", "}"])
    return "\n".join(parts).rstrip() + "\n"


def generate_go_schema(schema: Schema, package: str = GO_DATA_PACKAGE) -> str:
    """生成 Go 侧通用校验器使用的 schema JSON 常量与 typed enum。"""

    data = schema.to_json()
    if "`" in data:
        raise SchemaError("schema JSON contains backtick; cannot embed in Go raw string")
    parts = [
        "// Code generated by tools/excelgen/gen.sh; DO NOT EDIT.",
        f"package {package}",
        "",
        "const generatedSchemaJSON = `" + data + "`",
        "",
    ]
    seen_enum_types: set[str] = set()
    for msg in schema.messages.values():
        for field in msg.fields:
            if field.kind != "enum" or field.enum is None:
                if field.rules("ops"):
                    raise SchemaError(f"{msg.name}.{field.name}: @ops requires enum field")
                continue
            type_name = msg.name + _camel(field.name)
            if type_name in seen_enum_types:
                raise SchemaError(f"duplicate generated enum type {type_name}")
            seen_enum_types.add(type_name)
            parts.append(_generate_enum(msg, field))
    return "\n".join(parts).rstrip() + "\n"
