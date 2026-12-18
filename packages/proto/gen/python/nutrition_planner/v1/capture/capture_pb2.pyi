from nutrition_planner.v1.catalog import catalog_pb2 as _catalog_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class GetCaptureCapabilitiesRequest(_message.Message):
    __slots__ = ("workspace_id",)
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    def __init__(self, workspace_id: _Optional[str] = ...) -> None: ...

class CaptureCapability(_message.Message):
    __slots__ = ("state", "reason")
    STATE_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    state: str
    reason: str
    def __init__(self, state: _Optional[str] = ..., reason: _Optional[str] = ...) -> None: ...

class GetCaptureCapabilitiesResponse(_message.Message):
    __slots__ = ("nutrition", "assistance")
    NUTRITION_FIELD_NUMBER: _ClassVar[int]
    ASSISTANCE_FIELD_NUMBER: _ClassVar[int]
    nutrition: CaptureCapability
    assistance: CaptureCapability
    def __init__(self, nutrition: _Optional[_Union[CaptureCapability, _Mapping]] = ..., assistance: _Optional[_Union[CaptureCapability, _Mapping]] = ...) -> None: ...

class SearchFoodsRequest(_message.Message):
    __slots__ = ("workspace_id", "query")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    QUERY_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    query: str
    def __init__(self, workspace_id: _Optional[str] = ..., query: _Optional[str] = ...) -> None: ...

class FoodMatch(_message.Message):
    __slots__ = ("source_id", "name", "brand", "data_type")
    SOURCE_ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    BRAND_FIELD_NUMBER: _ClassVar[int]
    DATA_TYPE_FIELD_NUMBER: _ClassVar[int]
    source_id: str
    name: str
    brand: str
    data_type: str
    def __init__(self, source_id: _Optional[str] = ..., name: _Optional[str] = ..., brand: _Optional[str] = ..., data_type: _Optional[str] = ...) -> None: ...

class SearchFoodsResponse(_message.Message):
    __slots__ = ("matches",)
    MATCHES_FIELD_NUMBER: _ClassVar[int]
    matches: _containers.RepeatedCompositeFieldContainer[FoodMatch]
    def __init__(self, matches: _Optional[_Iterable[_Union[FoodMatch, _Mapping]]] = ...) -> None: ...

class ReviewFoodRequest(_message.Message):
    __slots__ = ("workspace_id", "source_id")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    SOURCE_ID_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    source_id: str
    def __init__(self, workspace_id: _Optional[str] = ..., source_id: _Optional[str] = ...) -> None: ...

class ReviewFoodResponse(_message.Message):
    __slots__ = ("review_id", "candidate", "observed_at", "source_version", "data_type", "warnings")
    REVIEW_ID_FIELD_NUMBER: _ClassVar[int]
    CANDIDATE_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_AT_FIELD_NUMBER: _ClassVar[int]
    SOURCE_VERSION_FIELD_NUMBER: _ClassVar[int]
    DATA_TYPE_FIELD_NUMBER: _ClassVar[int]
    WARNINGS_FIELD_NUMBER: _ClassVar[int]
    review_id: str
    candidate: _catalog_pb2.CatalogRevision
    observed_at: str
    source_version: str
    data_type: str
    warnings: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, review_id: _Optional[str] = ..., candidate: _Optional[_Union[_catalog_pb2.CatalogRevision, _Mapping]] = ..., observed_at: _Optional[str] = ..., source_version: _Optional[str] = ..., data_type: _Optional[str] = ..., warnings: _Optional[_Iterable[str]] = ...) -> None: ...

class SaveFoodRequest(_message.Message):
    __slots__ = ("workspace_id", "review_id")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    REVIEW_ID_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    review_id: str
    def __init__(self, workspace_id: _Optional[str] = ..., review_id: _Optional[str] = ...) -> None: ...

class SaveFoodResponse(_message.Message):
    __slots__ = ("revision",)
    REVISION_FIELD_NUMBER: _ClassVar[int]
    revision: _catalog_pb2.CatalogRevision
    def __init__(self, revision: _Optional[_Union[_catalog_pb2.CatalogRevision, _Mapping]] = ...) -> None: ...

class ExtractMealRequest(_message.Message):
    __slots__ = ("workspace_id", "source_text")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    SOURCE_TEXT_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    source_text: str
    def __init__(self, workspace_id: _Optional[str] = ..., source_text: _Optional[str] = ...) -> None: ...

class MealIngredientCandidate(_message.Message):
    __slots__ = ("source_line",)
    SOURCE_LINE_FIELD_NUMBER: _ClassVar[int]
    source_line: str
    def __init__(self, source_line: _Optional[str] = ...) -> None: ...

class ExtractMealResponse(_message.Message):
    __slots__ = ("name", "ingredients", "questions", "source_id", "schema_version")
    NAME_FIELD_NUMBER: _ClassVar[int]
    INGREDIENTS_FIELD_NUMBER: _ClassVar[int]
    QUESTIONS_FIELD_NUMBER: _ClassVar[int]
    SOURCE_ID_FIELD_NUMBER: _ClassVar[int]
    SCHEMA_VERSION_FIELD_NUMBER: _ClassVar[int]
    name: str
    ingredients: _containers.RepeatedCompositeFieldContainer[MealIngredientCandidate]
    questions: _containers.RepeatedScalarFieldContainer[str]
    source_id: str
    schema_version: int
    def __init__(self, name: _Optional[str] = ..., ingredients: _Optional[_Iterable[_Union[MealIngredientCandidate, _Mapping]]] = ..., questions: _Optional[_Iterable[str]] = ..., source_id: _Optional[str] = ..., schema_version: _Optional[int] = ...) -> None: ...

class MealAttachment(_message.Message):
    __slots__ = ("filename", "content")
    FILENAME_FIELD_NUMBER: _ClassVar[int]
    CONTENT_FIELD_NUMBER: _ClassVar[int]
    filename: str
    content: bytes
    def __init__(self, filename: _Optional[str] = ..., content: _Optional[bytes] = ...) -> None: ...

class StageMealImportRequest(_message.Message):
    __slots__ = ("workspace_id", "url", "attachment", "notes")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    URL_FIELD_NUMBER: _ClassVar[int]
    ATTACHMENT_FIELD_NUMBER: _ClassVar[int]
    NOTES_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    url: str
    attachment: MealAttachment
    notes: str
    def __init__(self, workspace_id: _Optional[str] = ..., url: _Optional[str] = ..., attachment: _Optional[_Union[MealAttachment, _Mapping]] = ..., notes: _Optional[str] = ...) -> None: ...

class MealImportRequest(_message.Message):
    __slots__ = ("workspace_id", "id", "expected_attempts")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    ID_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_ATTEMPTS_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    id: str
    expected_attempts: int
    def __init__(self, workspace_id: _Optional[str] = ..., id: _Optional[str] = ..., expected_attempts: _Optional[int] = ...) -> None: ...

class MealImport(_message.Message):
    __slots__ = ("id", "state", "source_kind", "source_name", "original_text", "final_url", "observed_at", "attempts", "error_code", "proposal", "source_digest", "instructions")
    ID_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    SOURCE_KIND_FIELD_NUMBER: _ClassVar[int]
    SOURCE_NAME_FIELD_NUMBER: _ClassVar[int]
    ORIGINAL_TEXT_FIELD_NUMBER: _ClassVar[int]
    FINAL_URL_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_AT_FIELD_NUMBER: _ClassVar[int]
    ATTEMPTS_FIELD_NUMBER: _ClassVar[int]
    ERROR_CODE_FIELD_NUMBER: _ClassVar[int]
    PROPOSAL_FIELD_NUMBER: _ClassVar[int]
    SOURCE_DIGEST_FIELD_NUMBER: _ClassVar[int]
    INSTRUCTIONS_FIELD_NUMBER: _ClassVar[int]
    id: str
    state: str
    source_kind: str
    source_name: str
    original_text: str
    final_url: str
    observed_at: str
    attempts: int
    error_code: str
    proposal: ExtractMealResponse
    source_digest: str
    instructions: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, id: _Optional[str] = ..., state: _Optional[str] = ..., source_kind: _Optional[str] = ..., source_name: _Optional[str] = ..., original_text: _Optional[str] = ..., final_url: _Optional[str] = ..., observed_at: _Optional[str] = ..., attempts: _Optional[int] = ..., error_code: _Optional[str] = ..., proposal: _Optional[_Union[ExtractMealResponse, _Mapping]] = ..., source_digest: _Optional[str] = ..., instructions: _Optional[_Iterable[str]] = ...) -> None: ...
