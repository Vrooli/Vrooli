from react_component_library.v1.shared import shared_pb2 as _shared_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class CaptureCandidateRequest(_message.Message):
    __slots__ = ("render", "expected_render_hash", "idempotency_key", "width", "height")
    RENDER_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_RENDER_HASH_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    WIDTH_FIELD_NUMBER: _ClassVar[int]
    HEIGHT_FIELD_NUMBER: _ClassVar[int]
    render: _shared_pb2.RenderCandidateRequest
    expected_render_hash: str
    idempotency_key: str
    width: int
    height: int
    def __init__(self, render: _Optional[_Union[_shared_pb2.RenderCandidateRequest, _Mapping]] = ..., expected_render_hash: _Optional[str] = ..., idempotency_key: _Optional[str] = ..., width: _Optional[int] = ..., height: _Optional[int] = ...) -> None: ...

class GetCaptureRequest(_message.Message):
    __slots__ = ("id",)
    ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    def __init__(self, id: _Optional[str] = ...) -> None: ...

class CapturedRegionGeometry(_message.Message):
    __slots__ = ("region", "x", "y", "width", "height")
    REGION_FIELD_NUMBER: _ClassVar[int]
    X_FIELD_NUMBER: _ClassVar[int]
    Y_FIELD_NUMBER: _ClassVar[int]
    WIDTH_FIELD_NUMBER: _ClassVar[int]
    HEIGHT_FIELD_NUMBER: _ClassVar[int]
    region: str
    x: float
    y: float
    width: float
    height: float
    def __init__(self, region: _Optional[str] = ..., x: _Optional[float] = ..., y: _Optional[float] = ..., width: _Optional[float] = ..., height: _Optional[float] = ...) -> None: ...

class CapturedTargetEvidence(_message.Message):
    __slots__ = ("render_hash", "width", "height", "regions")
    RENDER_HASH_FIELD_NUMBER: _ClassVar[int]
    WIDTH_FIELD_NUMBER: _ClassVar[int]
    HEIGHT_FIELD_NUMBER: _ClassVar[int]
    REGIONS_FIELD_NUMBER: _ClassVar[int]
    render_hash: str
    width: float
    height: float
    regions: _containers.RepeatedCompositeFieldContainer[CapturedRegionGeometry]
    def __init__(self, render_hash: _Optional[str] = ..., width: _Optional[float] = ..., height: _Optional[float] = ..., regions: _Optional[_Iterable[_Union[CapturedRegionGeometry, _Mapping]]] = ...) -> None: ...

class CaptureArtifact(_message.Message):
    __slots__ = ("kind", "reference", "evidence")
    KIND_FIELD_NUMBER: _ClassVar[int]
    REFERENCE_FIELD_NUMBER: _ClassVar[int]
    EVIDENCE_FIELD_NUMBER: _ClassVar[int]
    kind: str
    reference: str
    evidence: CapturedTargetEvidence
    def __init__(self, kind: _Optional[str] = ..., reference: _Optional[str] = ..., evidence: _Optional[_Union[CapturedTargetEvidence, _Mapping]] = ...) -> None: ...

class CaptureOperation(_message.Message):
    __slots__ = ("id", "state", "producer_id", "candidate", "target", "width", "height", "artifacts", "detail", "version", "previous_id")
    ID_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    PRODUCER_ID_FIELD_NUMBER: _ClassVar[int]
    CANDIDATE_FIELD_NUMBER: _ClassVar[int]
    TARGET_FIELD_NUMBER: _ClassVar[int]
    WIDTH_FIELD_NUMBER: _ClassVar[int]
    HEIGHT_FIELD_NUMBER: _ClassVar[int]
    ARTIFACTS_FIELD_NUMBER: _ClassVar[int]
    DETAIL_FIELD_NUMBER: _ClassVar[int]
    VERSION_FIELD_NUMBER: _ClassVar[int]
    PREVIOUS_ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    state: str
    producer_id: str
    candidate: _shared_pb2.CandidateReference
    target: _shared_pb2.CompositionRenderTarget
    width: int
    height: int
    artifacts: _containers.RepeatedCompositeFieldContainer[CaptureArtifact]
    detail: str
    version: int
    previous_id: str
    def __init__(self, id: _Optional[str] = ..., state: _Optional[str] = ..., producer_id: _Optional[str] = ..., candidate: _Optional[_Union[_shared_pb2.CandidateReference, _Mapping]] = ..., target: _Optional[_Union[_shared_pb2.CompositionRenderTarget, _Mapping]] = ..., width: _Optional[int] = ..., height: _Optional[int] = ..., artifacts: _Optional[_Iterable[_Union[CaptureArtifact, _Mapping]]] = ..., detail: _Optional[str] = ..., version: _Optional[int] = ..., previous_id: _Optional[str] = ...) -> None: ...

class GetCaptureScreenshotRequest(_message.Message):
    __slots__ = ("id", "reference")
    ID_FIELD_NUMBER: _ClassVar[int]
    REFERENCE_FIELD_NUMBER: _ClassVar[int]
    id: str
    reference: str
    def __init__(self, id: _Optional[str] = ..., reference: _Optional[str] = ...) -> None: ...

class CaptureScreenshot(_message.Message):
    __slots__ = ("reference", "url", "width", "height", "content_type")
    REFERENCE_FIELD_NUMBER: _ClassVar[int]
    URL_FIELD_NUMBER: _ClassVar[int]
    WIDTH_FIELD_NUMBER: _ClassVar[int]
    HEIGHT_FIELD_NUMBER: _ClassVar[int]
    CONTENT_TYPE_FIELD_NUMBER: _ClassVar[int]
    reference: str
    url: str
    width: int
    height: int
    content_type: str
    def __init__(self, reference: _Optional[str] = ..., url: _Optional[str] = ..., width: _Optional[int] = ..., height: _Optional[int] = ..., content_type: _Optional[str] = ...) -> None: ...

class RetryCaptureRequest(_message.Message):
    __slots__ = ("id", "idempotency_key")
    ID_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    id: str
    idempotency_key: str
    def __init__(self, id: _Optional[str] = ..., idempotency_key: _Optional[str] = ...) -> None: ...
