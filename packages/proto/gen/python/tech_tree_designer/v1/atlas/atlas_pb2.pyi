from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class World(_message.Message):
    __slots__ = ("id", "name", "description", "revision", "source_world_id", "source_revision", "updated_at", "document_count")
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    SOURCE_WORLD_ID_FIELD_NUMBER: _ClassVar[int]
    SOURCE_REVISION_FIELD_NUMBER: _ClassVar[int]
    UPDATED_AT_FIELD_NUMBER: _ClassVar[int]
    DOCUMENT_COUNT_FIELD_NUMBER: _ClassVar[int]
    id: str
    name: str
    description: str
    revision: int
    source_world_id: str
    source_revision: int
    updated_at: str
    document_count: int
    def __init__(self, id: _Optional[str] = ..., name: _Optional[str] = ..., description: _Optional[str] = ..., revision: _Optional[int] = ..., source_world_id: _Optional[str] = ..., source_revision: _Optional[int] = ..., updated_at: _Optional[str] = ..., document_count: _Optional[int] = ...) -> None: ...

class Commit(_message.Message):
    __slots__ = ("revision", "message", "request_id", "created_at", "changed", "document_count")
    REVISION_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_FIELD_NUMBER: _ClassVar[int]
    REQUEST_ID_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    CHANGED_FIELD_NUMBER: _ClassVar[int]
    DOCUMENT_COUNT_FIELD_NUMBER: _ClassVar[int]
    revision: int
    message: str
    request_id: str
    created_at: str
    changed: int
    document_count: int
    def __init__(self, revision: _Optional[int] = ..., message: _Optional[str] = ..., request_id: _Optional[str] = ..., created_at: _Optional[str] = ..., changed: _Optional[int] = ..., document_count: _Optional[int] = ...) -> None: ...

class ListWorldsRequest(_message.Message):
    __slots__ = ("cursor", "limit")
    CURSOR_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    cursor: str
    limit: int
    def __init__(self, cursor: _Optional[str] = ..., limit: _Optional[int] = ...) -> None: ...

class ListWorldsResponse(_message.Message):
    __slots__ = ("worlds", "next_cursor")
    WORLDS_FIELD_NUMBER: _ClassVar[int]
    NEXT_CURSOR_FIELD_NUMBER: _ClassVar[int]
    worlds: _containers.RepeatedCompositeFieldContainer[World]
    next_cursor: str
    def __init__(self, worlds: _Optional[_Iterable[_Union[World, _Mapping]]] = ..., next_cursor: _Optional[str] = ...) -> None: ...

class CreateWorldRequest(_message.Message):
    __slots__ = ("name", "description", "request_id", "source_world_id", "source_revision", "import_ontology")
    NAME_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    REQUEST_ID_FIELD_NUMBER: _ClassVar[int]
    SOURCE_WORLD_ID_FIELD_NUMBER: _ClassVar[int]
    SOURCE_REVISION_FIELD_NUMBER: _ClassVar[int]
    IMPORT_ONTOLOGY_FIELD_NUMBER: _ClassVar[int]
    name: str
    description: str
    request_id: str
    source_world_id: str
    source_revision: int
    import_ontology: bool
    def __init__(self, name: _Optional[str] = ..., description: _Optional[str] = ..., request_id: _Optional[str] = ..., source_world_id: _Optional[str] = ..., source_revision: _Optional[int] = ..., import_ontology: _Optional[bool] = ...) -> None: ...

class CreateWorldResponse(_message.Message):
    __slots__ = ("world", "replayed")
    WORLD_FIELD_NUMBER: _ClassVar[int]
    REPLAYED_FIELD_NUMBER: _ClassVar[int]
    world: World
    replayed: bool
    def __init__(self, world: _Optional[_Union[World, _Mapping]] = ..., replayed: _Optional[bool] = ...) -> None: ...

class Document(_message.Message):
    __slots__ = ("kind", "id", "json", "revision")
    KIND_FIELD_NUMBER: _ClassVar[int]
    ID_FIELD_NUMBER: _ClassVar[int]
    JSON_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    kind: str
    id: str
    json: str
    revision: int
    def __init__(self, kind: _Optional[str] = ..., id: _Optional[str] = ..., json: _Optional[str] = ..., revision: _Optional[int] = ...) -> None: ...

class LoadWorldRequest(_message.Message):
    __slots__ = ("world_id", "revision", "cursor", "limit", "kind", "parent", "query", "id", "target")
    WORLD_ID_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    CURSOR_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    PARENT_FIELD_NUMBER: _ClassVar[int]
    QUERY_FIELD_NUMBER: _ClassVar[int]
    ID_FIELD_NUMBER: _ClassVar[int]
    TARGET_FIELD_NUMBER: _ClassVar[int]
    world_id: str
    revision: int
    cursor: str
    limit: int
    kind: str
    parent: str
    query: str
    id: str
    target: str
    def __init__(self, world_id: _Optional[str] = ..., revision: _Optional[int] = ..., cursor: _Optional[str] = ..., limit: _Optional[int] = ..., kind: _Optional[str] = ..., parent: _Optional[str] = ..., query: _Optional[str] = ..., id: _Optional[str] = ..., target: _Optional[str] = ...) -> None: ...

class LoadWorldResponse(_message.Message):
    __slots__ = ("world", "documents", "next_cursor", "total")
    WORLD_FIELD_NUMBER: _ClassVar[int]
    DOCUMENTS_FIELD_NUMBER: _ClassVar[int]
    NEXT_CURSOR_FIELD_NUMBER: _ClassVar[int]
    TOTAL_FIELD_NUMBER: _ClassVar[int]
    world: World
    documents: _containers.RepeatedCompositeFieldContainer[Document]
    next_cursor: str
    total: int
    def __init__(self, world: _Optional[_Union[World, _Mapping]] = ..., documents: _Optional[_Iterable[_Union[Document, _Mapping]]] = ..., next_cursor: _Optional[str] = ..., total: _Optional[int] = ...) -> None: ...

class Change(_message.Message):
    __slots__ = ("kind", "id", "json", "remove")
    KIND_FIELD_NUMBER: _ClassVar[int]
    ID_FIELD_NUMBER: _ClassVar[int]
    JSON_FIELD_NUMBER: _ClassVar[int]
    REMOVE_FIELD_NUMBER: _ClassVar[int]
    kind: str
    id: str
    json: str
    remove: bool
    def __init__(self, kind: _Optional[str] = ..., id: _Optional[str] = ..., json: _Optional[str] = ..., remove: _Optional[bool] = ...) -> None: ...

class CommitWorldRequest(_message.Message):
    __slots__ = ("world_id", "expected_revision", "request_id", "message", "changes")
    WORLD_ID_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    REQUEST_ID_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_FIELD_NUMBER: _ClassVar[int]
    CHANGES_FIELD_NUMBER: _ClassVar[int]
    world_id: str
    expected_revision: int
    request_id: str
    message: str
    changes: _containers.RepeatedCompositeFieldContainer[Change]
    def __init__(self, world_id: _Optional[str] = ..., expected_revision: _Optional[int] = ..., request_id: _Optional[str] = ..., message: _Optional[str] = ..., changes: _Optional[_Iterable[_Union[Change, _Mapping]]] = ...) -> None: ...

class CommitWorldResponse(_message.Message):
    __slots__ = ("world", "commit", "replayed")
    WORLD_FIELD_NUMBER: _ClassVar[int]
    COMMIT_FIELD_NUMBER: _ClassVar[int]
    REPLAYED_FIELD_NUMBER: _ClassVar[int]
    world: World
    commit: Commit
    replayed: bool
    def __init__(self, world: _Optional[_Union[World, _Mapping]] = ..., commit: _Optional[_Union[Commit, _Mapping]] = ..., replayed: _Optional[bool] = ...) -> None: ...

class ListHistoryRequest(_message.Message):
    __slots__ = ("world_id", "cursor", "limit", "kind", "id")
    WORLD_ID_FIELD_NUMBER: _ClassVar[int]
    CURSOR_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    ID_FIELD_NUMBER: _ClassVar[int]
    world_id: str
    cursor: str
    limit: int
    kind: str
    id: str
    def __init__(self, world_id: _Optional[str] = ..., cursor: _Optional[str] = ..., limit: _Optional[int] = ..., kind: _Optional[str] = ..., id: _Optional[str] = ...) -> None: ...

class ListHistoryResponse(_message.Message):
    __slots__ = ("commits", "next_cursor")
    COMMITS_FIELD_NUMBER: _ClassVar[int]
    NEXT_CURSOR_FIELD_NUMBER: _ClassVar[int]
    commits: _containers.RepeatedCompositeFieldContainer[Commit]
    next_cursor: str
    def __init__(self, commits: _Optional[_Iterable[_Union[Commit, _Mapping]]] = ..., next_cursor: _Optional[str] = ...) -> None: ...
