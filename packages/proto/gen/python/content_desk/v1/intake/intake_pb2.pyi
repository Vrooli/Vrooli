from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class Source(_message.Message):
    __slots__ = ("artifact_id", "revision_id", "producer", "import_intent")
    ARTIFACT_ID_FIELD_NUMBER: _ClassVar[int]
    REVISION_ID_FIELD_NUMBER: _ClassVar[int]
    PRODUCER_FIELD_NUMBER: _ClassVar[int]
    IMPORT_INTENT_FIELD_NUMBER: _ClassVar[int]
    artifact_id: str
    revision_id: str
    producer: str
    import_intent: str
    def __init__(self, artifact_id: _Optional[str] = ..., revision_id: _Optional[str] = ..., producer: _Optional[str] = ..., import_intent: _Optional[str] = ...) -> None: ...

class PreviewRequest(_message.Message):
    __slots__ = ("source", "raw_items_json")
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    RAW_ITEMS_JSON_FIELD_NUMBER: _ClassVar[int]
    source: Source
    raw_items_json: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, source: _Optional[_Union[Source, _Mapping]] = ..., raw_items_json: _Optional[_Iterable[str]] = ...) -> None: ...

class PreviewResponse(_message.Message):
    __slots__ = ("result_json",)
    RESULT_JSON_FIELD_NUMBER: _ClassVar[int]
    result_json: str
    def __init__(self, result_json: _Optional[str] = ...) -> None: ...

class AdmitRequest(_message.Message):
    __slots__ = ("source", "idempotency_key", "raw_items_json")
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    RAW_ITEMS_JSON_FIELD_NUMBER: _ClassVar[int]
    source: Source
    idempotency_key: str
    raw_items_json: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, source: _Optional[_Union[Source, _Mapping]] = ..., idempotency_key: _Optional[str] = ..., raw_items_json: _Optional[_Iterable[str]] = ...) -> None: ...

class AdmitResponse(_message.Message):
    __slots__ = ("result_json",)
    RESULT_JSON_FIELD_NUMBER: _ClassVar[int]
    result_json: str
    def __init__(self, result_json: _Optional[str] = ...) -> None: ...

class ListRequest(_message.Message):
    __slots__ = ("batch_id",)
    BATCH_ID_FIELD_NUMBER: _ClassVar[int]
    batch_id: str
    def __init__(self, batch_id: _Optional[str] = ...) -> None: ...

class ListResponse(_message.Message):
    __slots__ = ("result_json",)
    RESULT_JSON_FIELD_NUMBER: _ClassVar[int]
    result_json: str
    def __init__(self, result_json: _Optional[str] = ...) -> None: ...

class ReconcileRequest(_message.Message):
    __slots__ = ("batch_id", "source", "raw_items_json")
    BATCH_ID_FIELD_NUMBER: _ClassVar[int]
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    RAW_ITEMS_JSON_FIELD_NUMBER: _ClassVar[int]
    batch_id: str
    source: Source
    raw_items_json: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, batch_id: _Optional[str] = ..., source: _Optional[_Union[Source, _Mapping]] = ..., raw_items_json: _Optional[_Iterable[str]] = ...) -> None: ...

class ReconcileResponse(_message.Message):
    __slots__ = ("result_json",)
    RESULT_JSON_FIELD_NUMBER: _ClassVar[int]
    result_json: str
    def __init__(self, result_json: _Optional[str] = ...) -> None: ...

class PromoteRequest(_message.Message):
    __slots__ = ("batch_id", "external_id", "expected_receipt_id", "variant_ids", "channel", "format", "post_type_id", "campaign_id", "project_id")
    BATCH_ID_FIELD_NUMBER: _ClassVar[int]
    EXTERNAL_ID_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_RECEIPT_ID_FIELD_NUMBER: _ClassVar[int]
    VARIANT_IDS_FIELD_NUMBER: _ClassVar[int]
    CHANNEL_FIELD_NUMBER: _ClassVar[int]
    FORMAT_FIELD_NUMBER: _ClassVar[int]
    POST_TYPE_ID_FIELD_NUMBER: _ClassVar[int]
    CAMPAIGN_ID_FIELD_NUMBER: _ClassVar[int]
    PROJECT_ID_FIELD_NUMBER: _ClassVar[int]
    batch_id: str
    external_id: str
    expected_receipt_id: str
    variant_ids: _containers.RepeatedScalarFieldContainer[str]
    channel: str
    format: str
    post_type_id: str
    campaign_id: str
    project_id: str
    def __init__(self, batch_id: _Optional[str] = ..., external_id: _Optional[str] = ..., expected_receipt_id: _Optional[str] = ..., variant_ids: _Optional[_Iterable[str]] = ..., channel: _Optional[str] = ..., format: _Optional[str] = ..., post_type_id: _Optional[str] = ..., campaign_id: _Optional[str] = ..., project_id: _Optional[str] = ...) -> None: ...

class PromoteResponse(_message.Message):
    __slots__ = ("result_json",)
    RESULT_JSON_FIELD_NUMBER: _ClassVar[int]
    result_json: str
    def __init__(self, result_json: _Optional[str] = ...) -> None: ...
