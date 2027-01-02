from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class Relation(_message.Message):
    __slots__ = ("id", "source_draft_id", "source_revision_id", "target_draft_id", "target_revision_id", "project_id", "kind", "primary")
    ID_FIELD_NUMBER: _ClassVar[int]
    SOURCE_DRAFT_ID_FIELD_NUMBER: _ClassVar[int]
    SOURCE_REVISION_ID_FIELD_NUMBER: _ClassVar[int]
    TARGET_DRAFT_ID_FIELD_NUMBER: _ClassVar[int]
    TARGET_REVISION_ID_FIELD_NUMBER: _ClassVar[int]
    PROJECT_ID_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    PRIMARY_FIELD_NUMBER: _ClassVar[int]
    id: str
    source_draft_id: str
    source_revision_id: str
    target_draft_id: str
    target_revision_id: str
    project_id: str
    kind: str
    primary: bool
    def __init__(self, id: _Optional[str] = ..., source_draft_id: _Optional[str] = ..., source_revision_id: _Optional[str] = ..., target_draft_id: _Optional[str] = ..., target_revision_id: _Optional[str] = ..., project_id: _Optional[str] = ..., kind: _Optional[str] = ..., primary: _Optional[bool] = ...) -> None: ...

class CreateRelationRequest(_message.Message):
    __slots__ = ("relation",)
    RELATION_FIELD_NUMBER: _ClassVar[int]
    relation: Relation
    def __init__(self, relation: _Optional[_Union[Relation, _Mapping]] = ...) -> None: ...

class CreateRelationResponse(_message.Message):
    __slots__ = ("relation",)
    RELATION_FIELD_NUMBER: _ClassVar[int]
    relation: Relation
    def __init__(self, relation: _Optional[_Union[Relation, _Mapping]] = ...) -> None: ...

class ListRelationsRequest(_message.Message):
    __slots__ = ("draft_id",)
    DRAFT_ID_FIELD_NUMBER: _ClassVar[int]
    draft_id: str
    def __init__(self, draft_id: _Optional[str] = ...) -> None: ...

class ListRelationsResponse(_message.Message):
    __slots__ = ("relations",)
    RELATIONS_FIELD_NUMBER: _ClassVar[int]
    relations: _containers.RepeatedCompositeFieldContainer[Relation]
    def __init__(self, relations: _Optional[_Iterable[_Union[Relation, _Mapping]]] = ...) -> None: ...

class Collection(_message.Message):
    __slots__ = ("id", "project_id", "name")
    ID_FIELD_NUMBER: _ClassVar[int]
    PROJECT_ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    id: str
    project_id: str
    name: str
    def __init__(self, id: _Optional[str] = ..., project_id: _Optional[str] = ..., name: _Optional[str] = ...) -> None: ...

class CreateCollectionRequest(_message.Message):
    __slots__ = ("project_id", "name")
    PROJECT_ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    project_id: str
    name: str
    def __init__(self, project_id: _Optional[str] = ..., name: _Optional[str] = ...) -> None: ...

class CreateCollectionResponse(_message.Message):
    __slots__ = ("collection",)
    COLLECTION_FIELD_NUMBER: _ClassVar[int]
    collection: Collection
    def __init__(self, collection: _Optional[_Union[Collection, _Mapping]] = ...) -> None: ...

class ListCollectionsRequest(_message.Message):
    __slots__ = ("project_id",)
    PROJECT_ID_FIELD_NUMBER: _ClassVar[int]
    project_id: str
    def __init__(self, project_id: _Optional[str] = ...) -> None: ...

class ListCollectionsResponse(_message.Message):
    __slots__ = ("collections",)
    COLLECTIONS_FIELD_NUMBER: _ClassVar[int]
    collections: _containers.RepeatedCompositeFieldContainer[Collection]
    def __init__(self, collections: _Optional[_Iterable[_Union[Collection, _Mapping]]] = ...) -> None: ...

class CollectionItem(_message.Message):
    __slots__ = ("collection_id", "draft_id", "revision_id")
    COLLECTION_ID_FIELD_NUMBER: _ClassVar[int]
    DRAFT_ID_FIELD_NUMBER: _ClassVar[int]
    REVISION_ID_FIELD_NUMBER: _ClassVar[int]
    collection_id: str
    draft_id: str
    revision_id: str
    def __init__(self, collection_id: _Optional[str] = ..., draft_id: _Optional[str] = ..., revision_id: _Optional[str] = ...) -> None: ...

class AddCollectionItemRequest(_message.Message):
    __slots__ = ("item",)
    ITEM_FIELD_NUMBER: _ClassVar[int]
    item: CollectionItem
    def __init__(self, item: _Optional[_Union[CollectionItem, _Mapping]] = ...) -> None: ...

class AddCollectionItemResponse(_message.Message):
    __slots__ = ("item",)
    ITEM_FIELD_NUMBER: _ClassVar[int]
    item: CollectionItem
    def __init__(self, item: _Optional[_Union[CollectionItem, _Mapping]] = ...) -> None: ...

class RemoveCollectionItemRequest(_message.Message):
    __slots__ = ("item",)
    ITEM_FIELD_NUMBER: _ClassVar[int]
    item: CollectionItem
    def __init__(self, item: _Optional[_Union[CollectionItem, _Mapping]] = ...) -> None: ...

class RemoveCollectionItemResponse(_message.Message):
    __slots__ = ("item",)
    ITEM_FIELD_NUMBER: _ClassVar[int]
    item: CollectionItem
    def __init__(self, item: _Optional[_Union[CollectionItem, _Mapping]] = ...) -> None: ...

class ListCollectionItemsRequest(_message.Message):
    __slots__ = ("collection_id",)
    COLLECTION_ID_FIELD_NUMBER: _ClassVar[int]
    collection_id: str
    def __init__(self, collection_id: _Optional[str] = ...) -> None: ...

class ListCollectionItemsResponse(_message.Message):
    __slots__ = ("items",)
    ITEMS_FIELD_NUMBER: _ClassVar[int]
    items: _containers.RepeatedCompositeFieldContainer[CollectionItem]
    def __init__(self, items: _Optional[_Iterable[_Union[CollectionItem, _Mapping]]] = ...) -> None: ...

class PreviewImpactRequest(_message.Message):
    __slots__ = ("draft_id", "operation")
    DRAFT_ID_FIELD_NUMBER: _ClassVar[int]
    OPERATION_FIELD_NUMBER: _ClassVar[int]
    draft_id: str
    operation: str
    def __init__(self, draft_id: _Optional[str] = ..., operation: _Optional[str] = ...) -> None: ...

class PreviewImpactResponse(_message.Message):
    __slots__ = ("draft_id", "operation", "relationships", "collection_memberships", "attachments", "has_draft_slot", "has_approval", "preview_only", "cascades_applied")
    DRAFT_ID_FIELD_NUMBER: _ClassVar[int]
    OPERATION_FIELD_NUMBER: _ClassVar[int]
    RELATIONSHIPS_FIELD_NUMBER: _ClassVar[int]
    COLLECTION_MEMBERSHIPS_FIELD_NUMBER: _ClassVar[int]
    ATTACHMENTS_FIELD_NUMBER: _ClassVar[int]
    HAS_DRAFT_SLOT_FIELD_NUMBER: _ClassVar[int]
    HAS_APPROVAL_FIELD_NUMBER: _ClassVar[int]
    PREVIEW_ONLY_FIELD_NUMBER: _ClassVar[int]
    CASCADES_APPLIED_FIELD_NUMBER: _ClassVar[int]
    draft_id: str
    operation: str
    relationships: int
    collection_memberships: int
    attachments: int
    has_draft_slot: bool
    has_approval: bool
    preview_only: bool
    cascades_applied: bool
    def __init__(self, draft_id: _Optional[str] = ..., operation: _Optional[str] = ..., relationships: _Optional[int] = ..., collection_memberships: _Optional[int] = ..., attachments: _Optional[int] = ..., has_draft_slot: _Optional[bool] = ..., has_approval: _Optional[bool] = ..., preview_only: _Optional[bool] = ..., cascades_applied: _Optional[bool] = ...) -> None: ...
