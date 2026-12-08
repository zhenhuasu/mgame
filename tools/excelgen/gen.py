#!/usr/bin/env python3
"""Parse Excel data tables and emit protobuf binary files."""

from __future__ import annotations

import argparse
import ast
import json
import sys
from datetime import datetime
from pathlib import Path
from typing import Any, Dict, Iterable, List, Optional, Sequence, Tuple

import openpyxl
from google.protobuf import descriptor_pb2, descriptor_pool, message_factory

REWARD_ITEM = 1
REWARD_CURRENCY = 2
SCHEDULE_TYPES = {"fixed", "weekly_range", "weekly_daily", "cycle"}
SCHEDULE_KEYS = {
    "type",
    "start_at",
    "end_at",
    "after_open_days",
    "start_weekday",
    "end_weekday",
    "weekdays",
    "start_time",
    "end_time",
    "duration_days",
    "interval_days",
}

ITEM_COLUMNS = (
    "id",
    "name",
    "desc",
    "type",
    "usable",
    "effect_type",
    "effect_value",
)
TASK_COLUMNS = (
    "id",
    "name",
    "desc",
    "condition_type",
    "target",
    "prev_task_id",
    "rewards",
)
PAYMENT_COLUMNS = (
    "id",
    "name",
    "desc",
    "type",
    "apple_product_id",
    "google_product_id",
    "price",
    "currency",
    "rewards",
    "enabled",
)
ACTIVITY_COLUMNS = (
    "id",
    "name",
    "desc",
    "schedule",
    "condition_type",
    "target",
    "rewards",
)


class DataError(Exception):
    pass


def load_message_types(path: Path) -> Dict[str, Any]:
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
    names = (
        "mgame.data.ItemTable",
        "mgame.data.TaskTable",
        "mgame.data.ActivityTable",
        "mgame.data.PaymentProductTable",
    )
    return {name: message_factory.GetMessageClass(pool.FindMessageTypeByName(name)) for name in names}


def cell_text(value: Any, field: str, row: int) -> str:
    if value is None:
        return ""
    if isinstance(value, bool):
        return "true" if value else "false"
    text = str(value).strip()
    return text


def cell_int(
    value: Any,
    field: str,
    row: int,
    default: Optional[int] = None,
    minimum: Optional[int] = None,
) -> int:
    if value is None or (isinstance(value, str) and value.strip() == ""):
        if default is None:
            raise DataError(f"row {row}: {field} required")
        result = default
    elif isinstance(value, bool):
        raise DataError(f"row {row}: {field} must be an integer")
    elif isinstance(value, int):
        result = value
    elif isinstance(value, float):
        if not value.is_integer():
            raise DataError(f"row {row}: {field} must be an integer")
        result = int(value)
    elif isinstance(value, str):
        try:
            result = int(value.strip())
        except ValueError as exc:
            raise DataError(f"row {row}: {field} must be an integer") from exc
    else:
        raise DataError(f"row {row}: {field} must be an integer")
    if minimum is not None and result < minimum:
        raise DataError(f"row {row}: {field} must be >= {minimum}")
    return result


def cell_bool(value: Any, field: str, row: int, default: bool = False) -> bool:
    if value is None or (isinstance(value, str) and value.strip() == ""):
        return default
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


def parse_array(value: Any, field: str, row: int) -> List[Any]:
    if value is None or (isinstance(value, str) and value.strip() == ""):
        raise DataError(f"row {row}: {field} required")
    if isinstance(value, (list, tuple)):
        return list(value)
    if not isinstance(value, str):
        raise DataError(f"row {row}: {field} must be an array")
    text = value.strip()
    try:
        parsed = json.loads(text)
    except json.JSONDecodeError:
        try:
            parsed = ast.literal_eval(text)
        except (ValueError, SyntaxError) as exc:
            raise DataError(f"row {row}: {field} is not a valid array") from exc
    if not isinstance(parsed, list):
        raise DataError(f"row {row}: {field} must be an array")
    return parsed


def parse_int_value(value: Any, field: str, row: int) -> int:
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


def parse_rewards(value: Any, row: int) -> List[Tuple[int, int, int]]:
    rows = parse_array(value, "rewards", row)
    if not rows:
        raise DataError(f"row {row}: rewards required")
    out: List[Tuple[int, int, int]] = []
    for index, item in enumerate(rows, start=1):
        if not isinstance(item, (list, tuple)) or len(item) != 3:
            raise DataError(f"row {row}: rewards[{index}] must be [type,id,count]")
        reward_type = parse_int_value(item[0], f"rewards[{index}].type", row)
        reward_id = parse_int_value(item[1], f"rewards[{index}].id", row)
        count = parse_int_value(item[2], f"rewards[{index}].count", row)
        if reward_type not in (REWARD_ITEM, REWARD_CURRENCY):
            raise DataError(f"row {row}: rewards[{index}].type must be 1 or 2")
        if reward_id < 0:
            raise DataError(f"row {row}: rewards[{index}].id must be >= 0")
        if count <= 0:
            raise DataError(f"row {row}: rewards[{index}].count must be > 0")
        out.append((reward_type, reward_id, count))
    return out


def parse_weekdays(value: Any, row: int) -> List[int]:
    items = parse_array(value, "schedule.weekdays", row)
    if not items:
        raise DataError(f"row {row}: schedule.weekdays required")
    out: List[int] = []
    seen = set()
    for item in items:
        day = parse_int_value(item, "schedule.weekdays", row)
        if day < 1 or day > 7:
            raise DataError(f"row {row}: schedule.weekdays must be 1..7")
        if day in seen:
            raise DataError(f"row {row}: duplicate weekday {day}")
        seen.add(day)
        out.append(day)
    return out


def parse_time(value: str, field: str, row: int) -> int:
    try:
        parsed = datetime.strptime(value, "%H:%M:%S")
    except ValueError as exc:
        raise DataError(f"row {row}: schedule.{field} must be HH:MM:SS") from exc
    return parsed.hour * 3600 + parsed.minute * 60 + parsed.second


def parse_rfc3339(value: str, field: str, row: int) -> datetime:
    try:
        parsed = datetime.fromisoformat(value.replace("Z", "+00:00"))
    except ValueError as exc:
        raise DataError(f"row {row}: schedule.{field} must be RFC3339") from exc
    if parsed.tzinfo is None:
        raise DataError(f"row {row}: schedule.{field} must include timezone")
    return parsed


def parse_schedule(value: Any, row: int) -> Dict[str, Any]:
    text = cell_text(value, "schedule", row)
    if text == "":
        raise DataError(f"row {row}: schedule required")
    try:
        obj = json.loads(text)
    except json.JSONDecodeError as exc:
        raise DataError(f"row {row}: schedule must be a JSON object") from exc
    if not isinstance(obj, dict):
        raise DataError(f"row {row}: schedule must be a JSON object")
    unknown = set(obj) - SCHEDULE_KEYS
    if unknown:
        raise DataError(f"row {row}: unknown schedule keys: {', '.join(sorted(unknown))}")
    schedule_type = cell_text(obj.get("type"), "schedule.type", row)
    if schedule_type not in SCHEDULE_TYPES:
        raise DataError(f"row {row}: schedule.type must be fixed|weekly_range|weekly_daily|cycle")
    after_open_days = cell_int(
        obj.get("after_open_days"), "schedule.after_open_days", row, default=0, minimum=0
    )
    out: Dict[str, Any] = {"type": schedule_type, "after_open_days": after_open_days}
    if schedule_type == "fixed":
        start_at = cell_text(obj.get("start_at"), "schedule.start_at", row)
        end_at = cell_text(obj.get("end_at"), "schedule.end_at", row)
        if start_at == "" or end_at == "":
            raise DataError(f"row {row}: schedule.start_at/end_at required")
        start = parse_rfc3339(start_at, "start_at", row)
        end = parse_rfc3339(end_at, "end_at", row)
        if not start < end:
            raise DataError(f"row {row}: schedule.start_at must be before end_at")
        out["start_at"] = start_at
        out["end_at"] = end_at
    elif schedule_type == "weekly_range":
        out["start_weekday"] = cell_int(
            obj.get("start_weekday"), "schedule.start_weekday", row, minimum=1
        )
        out["end_weekday"] = cell_int(
            obj.get("end_weekday"), "schedule.end_weekday", row, minimum=1
        )
        if out["start_weekday"] > 7 or out["end_weekday"] > 7:
            raise DataError(f"row {row}: schedule weekdays must be 1..7")
    elif schedule_type == "weekly_daily":
        out["weekdays"] = parse_weekdays(obj.get("weekdays"), row)
        start_time = cell_text(obj.get("start_time"), "schedule.start_time", row)
        end_time = cell_text(obj.get("end_time"), "schedule.end_time", row)
        if start_time == "" or end_time == "":
            raise DataError(f"row {row}: schedule.start_time/end_time required")
        start = parse_time(start_time, "start_time", row)
        end = parse_time(end_time, "end_time", row)
        if start >= end:
            raise DataError(f"row {row}: schedule.start_time must be before end_time")
        out["start_time"] = start_time
        out["end_time"] = end_time
    else:  # cycle
        out["duration_days"] = cell_int(
            obj.get("duration_days"), "schedule.duration_days", row, minimum=1
        )
        out["interval_days"] = cell_int(
            obj.get("interval_days"), "schedule.interval_days", row, default=0, minimum=0
        )
    return out


def read_table(path: Path, columns: Sequence[str]) -> Iterable[Tuple[int, Dict[str, Any]]]:
    if not path.exists():
        raise DataError(f"file not found: {path}")
    workbook = openpyxl.load_workbook(path, read_only=True, data_only=True)
    try:
        sheet = workbook.active
        rows = list(sheet.iter_rows(values_only=True))
    finally:
        workbook.close()
    if not rows:
        raise DataError(f"{path}: empty workbook")
    header_index = -1
    headers: List[str] = []
    for index, row in enumerate(rows):
        candidate = [cell_text(value, "header", index + 1) for value in row]
        if any(candidate):
            header_index = index
            headers = candidate
            break
    if header_index < 0:
        raise DataError(f"{path}: empty workbook")
    index_by_name = {name: i for i, name in enumerate(headers) if name}
    missing = [name for name in columns if name not in index_by_name]
    if missing:
        raise DataError(f"{path}: missing columns: {', '.join(missing)}")
    known = set(columns)
    extra = [name for name in headers if name and name not in known]
    if extra:
        print(f"warning: {path}: ignoring extra columns: {', '.join(extra)}", file=sys.stderr)
    for offset, row in enumerate(rows[header_index + 1 :], start=header_index + 2):
        if not any(value is not None and str(value).strip() != "" for value in row):
            continue
        record = {
            name: row[index_by_name[name]] if index_by_name[name] < len(row) else None
            for name in columns
        }
        yield offset, record


def load_items(path: Path, messages: Dict[str, Any]) -> Tuple[Any, Dict[int, str]]:
    table = messages["mgame.data.ItemTable"](version=1)
    ids: Dict[int, str] = {}
    for row, record in read_table(path, ITEM_COLUMNS):
        item_id = cell_int(record["id"], "id", row, minimum=1)
        if item_id in ids:
            raise DataError(f"row {row}: duplicate item id {item_id}")
        name = cell_text(record["name"], "name", row)
        if name == "":
            raise DataError(f"row {row}: name required")
        usable = cell_bool(record["usable"], "usable", row)
        effect_type = cell_text(record["effect_type"], "effect_type", row)
        effect_value = cell_int(
            record["effect_value"], "effect_value", row, default=0, minimum=0
        )
        if usable:
            if effect_type == "":
                raise DataError(f"row {row}: effect_type required for usable item")
            if effect_value <= 0:
                raise DataError(f"row {row}: effect_value must be > 0 for usable item")
        table.items.add(
            id=item_id,
            name=name,
            desc=cell_text(record["desc"], "desc", row),
            type=cell_text(record["type"], "type", row),
            usable=usable,
            effect_type=effect_type,
            effect_value=effect_value,
        )
        ids[item_id] = name
    if not table.items:
        raise DataError(f"{path}: no items")
    return table, ids


def load_tasks(path: Path, item_ids: Dict[int, str], messages: Dict[str, Any]) -> Any:
    table = messages["mgame.data.TaskTable"](version=1)
    seen = set()
    prev_ids: Dict[str, str] = {}
    for row, record in read_table(path, TASK_COLUMNS):
        task_id = cell_text(record["id"], "id", row)
        if task_id == "":
            raise DataError(f"row {row}: id required")
        if task_id in seen:
            raise DataError(f"row {row}: duplicate task id {task_id}")
        seen.add(task_id)
        name = cell_text(record["name"], "name", row)
        if name == "":
            raise DataError(f"row {row}: name required")
        condition_type = cell_text(record["condition_type"], "condition_type", row)
        if condition_type == "":
            raise DataError(f"row {row}: condition_type required")
        target = cell_int(record["target"], "target", row, minimum=1)
        rewards = parse_rewards(record["rewards"], row)
        for reward_type, reward_id, _ in rewards:
            if reward_type == REWARD_ITEM and reward_id not in item_ids:
                raise DataError(f"row {row}: reward item {reward_id} not found in items.xlsx")
        prev_task_id = cell_text(record["prev_task_id"], "prev_task_id", row)
        task = table.tasks.add(
            id=task_id,
            name=name,
            desc=cell_text(record["desc"], "desc", row),
            condition_type=condition_type,
            target=target,
            prev_task_id=prev_task_id,
        )
        for reward_type, reward_id, count in rewards:
            task.rewards.add(type=reward_type, id=reward_id, count=count)
        prev_ids[task_id] = prev_task_id
    if not table.tasks:
        raise DataError(f"{path}: no tasks")
    for task_id, prev in prev_ids.items():
        if prev and prev not in seen:
            raise DataError(f"task {task_id}: prev_task_id {prev} not found")
    check_task_cycles(prev_ids)
    return table


def check_task_cycles(prev_ids: Dict[str, str]) -> None:
    state: Dict[str, int] = {}

    def visit(task_id: str) -> None:
        current = state.get(task_id, 0)
        if current == 1:
            raise DataError(f"task dependency cycle at {task_id}")
        if current == 2:
            return
        state[task_id] = 1
        prev = prev_ids.get(task_id, "")
        if prev:
            visit(prev)
        state[task_id] = 2

    for task_id in prev_ids:
        visit(task_id)


def load_activities(path: Path, item_ids: Dict[int, str], messages: Dict[str, Any]) -> Any:
    table = messages["mgame.data.ActivityTable"](version=1)
    seen = set()
    for row, record in read_table(path, ACTIVITY_COLUMNS):
        activity_id = cell_text(record["id"], "id", row)
        if activity_id == "":
            raise DataError(f"row {row}: id required")
        if activity_id in seen:
            raise DataError(f"row {row}: duplicate activity id {activity_id}")
        seen.add(activity_id)
        name = cell_text(record["name"], "name", row)
        if name == "":
            raise DataError(f"row {row}: name required")
        condition_type = cell_text(record["condition_type"], "condition_type", row)
        if condition_type not in ("level", "login"):
            raise DataError(f"row {row}: condition_type must be level|login")
        target = cell_int(record["target"], "target", row, minimum=1)
        rewards = parse_rewards(record["rewards"], row)
        for reward_type, reward_id, _ in rewards:
            if reward_type == REWARD_ITEM and reward_id not in item_ids:
                raise DataError(
                    f"row {row}: activity reward item {reward_id} not found in items.xlsx"
                )
        schedule = parse_schedule(record["schedule"], row)
        activity = table.activities.add(
            id=activity_id,
            name=name,
            desc=cell_text(record["desc"], "desc", row),
            condition_type=condition_type,
            target=target,
        )
        activity.schedule.type = schedule["type"]
        activity.schedule.after_open_days = schedule.get("after_open_days", 0)
        if schedule["type"] == "fixed":
            activity.schedule.start_at = schedule["start_at"]
            activity.schedule.end_at = schedule["end_at"]
        elif schedule["type"] == "weekly_range":
            activity.schedule.start_weekday = schedule["start_weekday"]
            activity.schedule.end_weekday = schedule["end_weekday"]
        elif schedule["type"] == "weekly_daily":
            activity.schedule.weekdays.extend(schedule["weekdays"])
            activity.schedule.start_time = schedule["start_time"]
            activity.schedule.end_time = schedule["end_time"]
        else:
            activity.schedule.duration_days = schedule["duration_days"]
            activity.schedule.interval_days = schedule["interval_days"]
        for reward_type, reward_id, count in rewards:
            activity.rewards.add(type=reward_type, id=reward_id, count=count)
    if not table.activities:
        raise DataError(f"{path}: no activities")
    return table


def load_payments(path: Path, item_ids: Dict[int, str], messages: Dict[str, Any]) -> Any:
    table = messages["mgame.data.PaymentProductTable"](version=1)
    seen = set()
    apple_ids = set()
    google_ids = set()
    for row, record in read_table(path, PAYMENT_COLUMNS):
        product_id = cell_text(record["id"], "id", row)
        if product_id == "":
            raise DataError(f"row {row}: id required")
        if product_id in seen:
            raise DataError(f"row {row}: duplicate product id {product_id}")
        seen.add(product_id)
        name = cell_text(record["name"], "name", row)
        if name == "":
            raise DataError(f"row {row}: name required")
        product_type = cell_text(record["type"], "type", row)
        if product_type not in ("consumable", "non_consumable", "subscription"):
            raise DataError(f"row {row}: type must be consumable|non_consumable|subscription")
        apple_id = cell_text(record["apple_product_id"], "apple_product_id", row)
        google_id = cell_text(record["google_product_id"], "google_product_id", row)
        if apple_id == "" and google_id == "":
            raise DataError(f"row {row}: apple_product_id or google_product_id required")
        if apple_id and apple_id in apple_ids:
            raise DataError(f"row {row}: duplicate apple_product_id {apple_id}")
        if google_id and google_id in google_ids:
            raise DataError(f"row {row}: duplicate google_product_id {google_id}")
        if apple_id:
            apple_ids.add(apple_id)
        if google_id:
            google_ids.add(google_id)
        price = cell_int(record["price"], "price", row, default=0, minimum=0)
        currency = cell_text(record["currency"], "currency", row)
        if currency == "":
            raise DataError(f"row {row}: currency required")
        rewards = parse_rewards(record["rewards"], row)
        for reward_type, reward_id, _ in rewards:
            if reward_type == REWARD_ITEM and reward_id not in item_ids:
                raise DataError(f"row {row}: payment reward item {reward_id} not found in items.xlsx")
        product = table.products.add(
            id=product_id,
            name=name,
            desc=cell_text(record["desc"], "desc", row),
            type=product_type,
            apple_product_id=apple_id,
            google_product_id=google_id,
            price=price,
            currency=currency,
            enabled=cell_bool(record["enabled"], "enabled", row, default=True),
        )
        for reward_type, reward_id, count in rewards:
            product.rewards.add(type=reward_type, id=reward_id, count=count)
    if not table.products:
        raise DataError(f"{path}: no payment products")
    return table

def write_table(path: Path, table: Any) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    tmp = path.with_name(path.name + ".tmp")
    tmp.write_bytes(table.SerializeToString())
    tmp.replace(path)
    print(f"wrote {path} ({path.stat().st_size} bytes)")


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--items", default="data/excel/items.xlsx")
    parser.add_argument("--tasks", default="data/excel/tasks.xlsx")
    parser.add_argument("--activities", default="data/excel/activities.xlsx")
    parser.add_argument("--payments", default="data/excel/payments.xlsx")
    parser.add_argument("--descriptor", default="data/generated/gamedata.desc")
    parser.add_argument("--out-dir", default="data/generated")
    args = parser.parse_args()

    out_dir = Path(args.out_dir)
    try:
        messages = load_message_types(Path(args.descriptor))
        items, item_ids = load_items(Path(args.items), messages)
        tasks = load_tasks(Path(args.tasks), item_ids, messages)
        activities = load_activities(Path(args.activities), item_ids, messages)
        payments = load_payments(Path(args.payments), item_ids, messages)
    except DataError as exc:
        print(f"error: {exc}", file=sys.stderr)
        return 1

    write_table(out_dir / "items.pb", items)
    write_table(out_dir / "tasks.pb", tasks)
    write_table(out_dir / "activities.pb", activities)
    write_table(out_dir / "payments.pb", payments)
    print(
        f"generated items={len(items.items)} tasks={len(tasks.tasks)} "
        f"activities={len(activities.activities)} payments={len(payments.products)}"
    )
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
