"""A small JSON Schema checker for schema/report-v1.json (the harness takes no dependency).

It knows the keywords that schema uses: type, const, enum, properties, required,
additionalProperties (false), items, minimum, maximum, minItems, maxItems, minLength, pattern
and $ref to "#/$defs/<name>". Anything else in a schema is an error, so the checker cannot
silently skip a rule.
"""

import json
import re
from pathlib import Path
from typing import Any

from tests.gotool import ROOT

SCHEMA_PATH = ROOT / "schema" / "report-v1.json"
KNOWN = {
    "$schema",
    "$id",
    "$defs",
    "$ref",
    "title",
    "description",
    "type",
    "const",
    "enum",
    "properties",
    "required",
    "additionalProperties",
    "items",
    "minimum",
    "maximum",
    "minItems",
    "maxItems",
    "minLength",
    "pattern",
}


def _is(value: Any, name: str) -> bool:
    if name == "object":
        return isinstance(value, dict)
    if name == "array":
        return isinstance(value, list)
    if name == "string":
        return isinstance(value, str)
    if name == "boolean":
        return isinstance(value, bool)
    if name == "null":
        return value is None
    if name == "integer":
        return isinstance(value, int) and not isinstance(value, bool)
    if name == "number":
        return isinstance(value, int | float) and not isinstance(value, bool)
    raise ValueError(f"unknown type {name!r} in the schema")


def _check(
    value: Any, schema: dict[str, Any], root: dict[str, Any], where: str, out: list[str]
) -> None:
    unknown = set(schema) - KNOWN
    if unknown:
        raise ValueError(f"{where}: schema keywords the checker does not know: {sorted(unknown)}")
    if "$ref" in schema:
        ref = schema["$ref"]
        if not ref.startswith("#/$defs/"):
            raise ValueError(f"{where}: unsupported $ref {ref!r}")
        _check(value, root["$defs"][ref.removeprefix("#/$defs/")], root, where, out)
        return
    if "type" in schema:
        names = schema["type"] if isinstance(schema["type"], list) else [schema["type"]]
        if not any(_is(value, n) for n in names):
            out.append(f"{where}: {value!r} is not of type {'/'.join(names)}")
            return
    if "const" in schema and value != schema["const"]:
        out.append(f"{where}: {value!r} is not {schema['const']!r}")
    if "enum" in schema and value not in schema["enum"]:
        out.append(f"{where}: {value!r} is not one of {schema['enum']}")
    if isinstance(value, int | float) and not isinstance(value, bool):
        if "minimum" in schema and value < schema["minimum"]:
            out.append(f"{where}: {value} is below {schema['minimum']}")
        if "maximum" in schema and value > schema["maximum"]:
            out.append(f"{where}: {value} is above {schema['maximum']}")
    if isinstance(value, str):
        if len(value) < schema.get("minLength", 0):
            out.append(f"{where}: {value!r} is shorter than {schema['minLength']}")
        if "pattern" in schema and not re.search(schema["pattern"], value):
            out.append(f"{where}: {value!r} does not match {schema['pattern']}")
    if isinstance(value, list):
        if len(value) < schema.get("minItems", 0):
            out.append(f"{where}: fewer than {schema['minItems']} items")
        if "maxItems" in schema and len(value) > schema["maxItems"]:
            out.append(f"{where}: more than {schema['maxItems']} items")
        if "items" in schema:
            for i, item in enumerate(value):
                _check(item, schema["items"], root, f"{where}[{i}]", out)
    if isinstance(value, dict):
        props = schema.get("properties", {})
        for name in schema.get("required", []):
            if name not in value:
                out.append(f"{where}: {name!r} is missing")
        if schema.get("additionalProperties") is False:
            for name in value:
                if name not in props:
                    out.append(f"{where}: unexpected member {name!r}")
        for name, sub in props.items():
            if name in value:
                _check(value[name], sub, root, f"{where}.{name}", out)


def load_schema() -> dict[str, Any]:
    schema = json.loads(SCHEMA_PATH.read_text())
    assert isinstance(schema, dict)
    return schema


def problems(document: Any, schema_path: Path = SCHEMA_PATH) -> list[str]:
    """What is wrong with document under the schema; an empty list when it validates."""
    schema = json.loads(schema_path.read_text())
    out: list[str] = []
    _check(document, schema, schema, "report", out)
    return out


def assert_valid(document: Any) -> None:
    found = problems(document)
    assert not found, "the report does not match schema/report-v1.json:\n" + "\n".join(found[:20])
