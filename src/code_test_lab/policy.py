"""Load and validate the repository's container execution policy."""

from __future__ import annotations

from pathlib import Path
from typing import Any

import yaml
from yaml.tokens import (
    BlockEndToken,
    BlockMappingStartToken,
    BlockSequenceStartToken,
    FlowMappingEndToken,
    FlowMappingStartToken,
    FlowSequenceEndToken,
    FlowSequenceStartToken,
)

from code_test_lab.execution_policy import PolicyError, validate_execution_policy

__all__ = ["PolicyError", "load_execution_policy"]

_MAX_POLICY_BYTES = 64 * 1024
_MAX_YAML_NODES = 10_000
_MAX_YAML_DEPTH = 32


class _UniqueKeySafeLoader(yaml.SafeLoader):
    """Safe YAML loader that rejects duplicate mapping keys."""

    def _validate_expansion_budget(self, node: yaml.Node) -> None:
        """Bound alias/merge expansion work before PyYAML copies merged entries."""
        active: set[int] = set()
        node_visits = 0
        mapping_entries = 0

        def visit(current: yaml.Node, depth: int) -> None:
            nonlocal node_visits, mapping_entries
            node_visits += 1
            if node_visits > _MAX_YAML_NODES or depth > _MAX_YAML_DEPTH:
                raise PolicyError("Policy YAML exceeds the structural expansion limits")
            identity = id(current)
            if identity in active:
                raise PolicyError("Policy YAML contains a recursive alias")
            active.add(identity)
            try:
                if isinstance(current, yaml.MappingNode):
                    mapping_entries += len(current.value)
                    if mapping_entries > _MAX_YAML_NODES:
                        raise PolicyError("Policy YAML exceeds the mapping expansion budget")
                    for key_node, value_node in current.value:
                        visit(key_node, depth + 1)
                        visit(value_node, depth + 1)
                elif isinstance(current, yaml.SequenceNode):
                    for child in current.value:
                        visit(child, depth + 1)
            finally:
                active.remove(identity)

        visit(node, 0)

    def _validate_mapping_tree(
        self, node: yaml.Node, visited: set[int] | None = None,
    ) -> None:
        """Reject duplicate keys in every source mapping, including merge operands."""
        if visited is None:
            visited = set()
        if id(node) in visited:
            return
        visited.add(id(node))

        if isinstance(node, yaml.MappingNode):
            direct_keys: set[Any] = set()
            seen_merge = False
            for key_node, value_node in node.value:
                if key_node.tag == "tag:yaml.org,2002:merge":
                    if seen_merge:
                        raise yaml.constructor.ConstructorError(
                            "while constructing a mapping", node.start_mark,
                            "found duplicate merge key '<<'", key_node.start_mark,
                        )
                    seen_merge = True
                    merge_nodes = (
                        value_node.value
                        if isinstance(value_node, yaml.SequenceNode)
                        else [value_node]
                    )
                    for merge_node in merge_nodes:
                        self._validate_mapping_tree(merge_node, visited)
                else:
                    key = self.construct_object(key_node, deep=True)
                    try:
                        duplicate = key in direct_keys
                    except TypeError as exc:
                        raise yaml.constructor.ConstructorError(
                            "while constructing a mapping", node.start_mark,
                            "found an unhashable key", key_node.start_mark,
                        ) from exc
                    if duplicate:
                        raise yaml.constructor.ConstructorError(
                            "while constructing a mapping", node.start_mark,
                            f"found duplicate key {key!r}", key_node.start_mark,
                        )
                    direct_keys.add(key)
                self._validate_mapping_tree(value_node, visited)
        elif isinstance(node, yaml.SequenceNode):
            for child in node.value:
                self._validate_mapping_tree(child, visited)

    def construct_document(self, node: yaml.Node) -> Any:
        """Validate the untouched source graph before PyYAML flattens merge nodes."""
        self._validate_expansion_budget(node)
        self._validate_mapping_tree(node)
        return super().construct_document(node)

    def construct_mapping(self, node: yaml.MappingNode, deep: bool = False) -> dict[Any, Any]:
        self.flatten_mapping(node)
        return super().construct_mapping(node, deep=deep)


def _validate_yaml_token_depth(policy_text: str) -> None:
    """Reject excessive collection nesting before PyYAML composes recursive nodes."""
    collection_starts = (
        BlockMappingStartToken,
        BlockSequenceStartToken,
        FlowMappingStartToken,
        FlowSequenceStartToken,
    )
    collection_ends = (BlockEndToken, FlowMappingEndToken, FlowSequenceEndToken)
    depth = 0
    for token in yaml.scan(policy_text):
        if isinstance(token, collection_starts):
            depth += 1
            if depth > _MAX_YAML_DEPTH:
                raise PolicyError("Policy YAML exceeds the structural expansion limits")
        elif isinstance(token, collection_ends):
            depth -= 1
            if depth < 0:
                raise PolicyError("Policy YAML contains invalid collection structure")


def load_execution_policy(path: Path) -> dict[str, Any]:
    """Load and validate the policy without executing external commands."""
    try:
        with path.open("rb") as stream:
            policy_bytes = stream.read(_MAX_POLICY_BYTES + 1)
        if len(policy_bytes) > _MAX_POLICY_BYTES:
            raise PolicyError(f"Policy file exceeds {_MAX_POLICY_BYTES} bytes")
        try:
            policy_text = policy_bytes.decode("utf-8")
        except UnicodeDecodeError as exc:
            raise PolicyError("Policy file must be valid UTF-8") from exc
        _validate_yaml_token_depth(policy_text)
        document = yaml.load(  # nosec B506 - custom loader inherits SafeLoader and rejects duplicate keys.
            policy_text,
            Loader=_UniqueKeySafeLoader,  # noqa: S506 - subclass of SafeLoader with duplicate-key rejection.
        )
    except PolicyError:
        raise
    except (KeyError, OSError, yaml.YAMLError) as exc:
        raise PolicyError(f"Unable to load policy: {exc}") from exc

    return validate_execution_policy(document)
