from google.protobuf import struct_pb2 as _struct_pb2
from react_component_library.v1.shared import shared_pb2 as _shared_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class GetPreviewBundleRequest(_message.Message):
    __slots__ = ("id",)
    ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    def __init__(self, id: _Optional[str] = ...) -> None: ...

class GetPreviewBundleResponse(_message.Message):
    __slots__ = ("js", "source_path", "sha256", "warnings")
    JS_FIELD_NUMBER: _ClassVar[int]
    SOURCE_PATH_FIELD_NUMBER: _ClassVar[int]
    SHA256_FIELD_NUMBER: _ClassVar[int]
    WARNINGS_FIELD_NUMBER: _ClassVar[int]
    js: str
    source_path: str
    sha256: str
    warnings: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, js: _Optional[str] = ..., source_path: _Optional[str] = ..., sha256: _Optional[str] = ..., warnings: _Optional[_Iterable[str]] = ...) -> None: ...

class CompositionAsset(_message.Message):
    __slots__ = ("catalog_id", "version", "export")
    CATALOG_ID_FIELD_NUMBER: _ClassVar[int]
    VERSION_FIELD_NUMBER: _ClassVar[int]
    EXPORT_FIELD_NUMBER: _ClassVar[int]
    catalog_id: str
    version: str
    export: str
    def __init__(self, catalog_id: _Optional[str] = ..., version: _Optional[str] = ..., export: _Optional[str] = ...) -> None: ...

class CompositionRegion(_message.Message):
    __slots__ = ("id", "asset", "slot", "required", "parent")
    ID_FIELD_NUMBER: _ClassVar[int]
    ASSET_FIELD_NUMBER: _ClassVar[int]
    SLOT_FIELD_NUMBER: _ClassVar[int]
    REQUIRED_FIELD_NUMBER: _ClassVar[int]
    PARENT_FIELD_NUMBER: _ClassVar[int]
    id: str
    asset: CompositionAsset
    slot: _containers.RepeatedScalarFieldContainer[str]
    required: bool
    parent: str
    def __init__(self, id: _Optional[str] = ..., asset: _Optional[_Union[CompositionAsset, _Mapping]] = ..., slot: _Optional[_Iterable[str]] = ..., required: _Optional[bool] = ..., parent: _Optional[str] = ...) -> None: ...

class GetCompositionBundleRequest(_message.Message):
    __slots__ = ("revision", "template", "regions")
    REVISION_FIELD_NUMBER: _ClassVar[int]
    TEMPLATE_FIELD_NUMBER: _ClassVar[int]
    REGIONS_FIELD_NUMBER: _ClassVar[int]
    revision: str
    template: CompositionAsset
    regions: _containers.RepeatedCompositeFieldContainer[CompositionRegion]
    def __init__(self, revision: _Optional[str] = ..., template: _Optional[_Union[CompositionAsset, _Mapping]] = ..., regions: _Optional[_Iterable[_Union[CompositionRegion, _Mapping]]] = ...) -> None: ...

class CompositionFixtureBinding(_message.Message):
    __slots__ = ("target", "asset", "version", "state", "field", "prop")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    ASSET_FIELD_NUMBER: _ClassVar[int]
    VERSION_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    FIELD_FIELD_NUMBER: _ClassVar[int]
    PROP_FIELD_NUMBER: _ClassVar[int]
    target: str
    asset: str
    version: str
    state: str
    field: str
    prop: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, target: _Optional[str] = ..., asset: _Optional[str] = ..., version: _Optional[str] = ..., state: _Optional[str] = ..., field: _Optional[str] = ..., prop: _Optional[_Iterable[str]] = ...) -> None: ...

class RenderCompositionRequest(_message.Message):
    __slots__ = ("composition", "bindings", "fixtures", "kit", "theme", "direction")
    COMPOSITION_FIELD_NUMBER: _ClassVar[int]
    BINDINGS_FIELD_NUMBER: _ClassVar[int]
    FIXTURES_FIELD_NUMBER: _ClassVar[int]
    KIT_FIELD_NUMBER: _ClassVar[int]
    THEME_FIELD_NUMBER: _ClassVar[int]
    DIRECTION_FIELD_NUMBER: _ClassVar[int]
    composition: GetCompositionBundleRequest
    bindings: _struct_pb2.Struct
    fixtures: _containers.RepeatedCompositeFieldContainer[CompositionFixtureBinding]
    kit: str
    theme: str
    direction: str
    def __init__(self, composition: _Optional[_Union[GetCompositionBundleRequest, _Mapping]] = ..., bindings: _Optional[_Union[_struct_pb2.Struct, _Mapping]] = ..., fixtures: _Optional[_Iterable[_Union[CompositionFixtureBinding, _Mapping]]] = ..., kit: _Optional[str] = ..., theme: _Optional[str] = ..., direction: _Optional[str] = ...) -> None: ...
