from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class ReviewRun(_message.Message):
    __slots__ = ("id", "draft_id", "outcome", "source_revision_id")
    ID_FIELD_NUMBER: _ClassVar[int]
    DRAFT_ID_FIELD_NUMBER: _ClassVar[int]
    OUTCOME_FIELD_NUMBER: _ClassVar[int]
    SOURCE_REVISION_ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    draft_id: str
    outcome: str
    source_revision_id: str
    def __init__(self, id: _Optional[str] = ..., draft_id: _Optional[str] = ..., outcome: _Optional[str] = ..., source_revision_id: _Optional[str] = ...) -> None: ...

class ListReviewRunsRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ListReviewRunsResponse(_message.Message):
    __slots__ = ("review_runs",)
    REVIEW_RUNS_FIELD_NUMBER: _ClassVar[int]
    review_runs: _containers.RepeatedCompositeFieldContainer[ReviewRun]
    def __init__(self, review_runs: _Optional[_Iterable[_Union[ReviewRun, _Mapping]]] = ...) -> None: ...

class Verdict(_message.Message):
    __slots__ = ("mode", "passed", "evidence", "finding")
    MODE_FIELD_NUMBER: _ClassVar[int]
    PASSED_FIELD_NUMBER: _ClassVar[int]
    EVIDENCE_FIELD_NUMBER: _ClassVar[int]
    FINDING_FIELD_NUMBER: _ClassVar[int]
    mode: str
    passed: bool
    evidence: str
    finding: str
    def __init__(self, mode: _Optional[str] = ..., passed: _Optional[bool] = ..., evidence: _Optional[str] = ..., finding: _Optional[str] = ...) -> None: ...

class ListRequiredReviewModesRequest(_message.Message):
    __slots__ = ("post_type_id",)
    POST_TYPE_ID_FIELD_NUMBER: _ClassVar[int]
    post_type_id: str
    def __init__(self, post_type_id: _Optional[str] = ...) -> None: ...

class ListRequiredReviewModesResponse(_message.Message):
    __slots__ = ("modes",)
    MODES_FIELD_NUMBER: _ClassVar[int]
    modes: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, modes: _Optional[_Iterable[str]] = ...) -> None: ...

class RecordReviewRunRequest(_message.Message):
    __slots__ = ("draft_id", "verdicts", "expected_revision_id", "expected_body")
    DRAFT_ID_FIELD_NUMBER: _ClassVar[int]
    VERDICTS_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_ID_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_BODY_FIELD_NUMBER: _ClassVar[int]
    draft_id: str
    verdicts: _containers.RepeatedCompositeFieldContainer[Verdict]
    expected_revision_id: str
    expected_body: str
    def __init__(self, draft_id: _Optional[str] = ..., verdicts: _Optional[_Iterable[_Union[Verdict, _Mapping]]] = ..., expected_revision_id: _Optional[str] = ..., expected_body: _Optional[str] = ...) -> None: ...

class RecordReviewRunResponse(_message.Message):
    __slots__ = ("review_run",)
    REVIEW_RUN_FIELD_NUMBER: _ClassVar[int]
    review_run: ReviewRun
    def __init__(self, review_run: _Optional[_Union[ReviewRun, _Mapping]] = ...) -> None: ...

class EditorialPackage(_message.Message):
    __slots__ = ("id", "draft_id", "source_revision_id", "scope", "body", "body_sha256", "package_sha256", "created_at", "manifest_json")
    ID_FIELD_NUMBER: _ClassVar[int]
    DRAFT_ID_FIELD_NUMBER: _ClassVar[int]
    SOURCE_REVISION_ID_FIELD_NUMBER: _ClassVar[int]
    SCOPE_FIELD_NUMBER: _ClassVar[int]
    BODY_FIELD_NUMBER: _ClassVar[int]
    BODY_SHA256_FIELD_NUMBER: _ClassVar[int]
    PACKAGE_SHA256_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    MANIFEST_JSON_FIELD_NUMBER: _ClassVar[int]
    id: str
    draft_id: str
    source_revision_id: str
    scope: str
    body: str
    body_sha256: str
    package_sha256: str
    created_at: str
    manifest_json: str
    def __init__(self, id: _Optional[str] = ..., draft_id: _Optional[str] = ..., source_revision_id: _Optional[str] = ..., scope: _Optional[str] = ..., body: _Optional[str] = ..., body_sha256: _Optional[str] = ..., package_sha256: _Optional[str] = ..., created_at: _Optional[str] = ..., manifest_json: _Optional[str] = ...) -> None: ...

class CreateEditorialPackageRequest(_message.Message):
    __slots__ = ("draft_id", "expected_revision_id", "idempotency_key", "expected_body")
    DRAFT_ID_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_ID_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_BODY_FIELD_NUMBER: _ClassVar[int]
    draft_id: str
    expected_revision_id: str
    idempotency_key: str
    expected_body: str
    def __init__(self, draft_id: _Optional[str] = ..., expected_revision_id: _Optional[str] = ..., idempotency_key: _Optional[str] = ..., expected_body: _Optional[str] = ...) -> None: ...

class CreateEditorialPackageResponse(_message.Message):
    __slots__ = ("editorial_package",)
    EDITORIAL_PACKAGE_FIELD_NUMBER: _ClassVar[int]
    editorial_package: EditorialPackage
    def __init__(self, editorial_package: _Optional[_Union[EditorialPackage, _Mapping]] = ...) -> None: ...

class GetEditorialPackageRequest(_message.Message):
    __slots__ = ("id",)
    ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    def __init__(self, id: _Optional[str] = ...) -> None: ...

class GetEditorialPackageResponse(_message.Message):
    __slots__ = ("editorial_package",)
    EDITORIAL_PACKAGE_FIELD_NUMBER: _ClassVar[int]
    editorial_package: EditorialPackage
    def __init__(self, editorial_package: _Optional[_Union[EditorialPackage, _Mapping]] = ...) -> None: ...
