import datetime

from google.protobuf import timestamp_pb2 as _timestamp_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class DeploymentTier(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    DEPLOYMENT_TIER_UNSPECIFIED: _ClassVar[DeploymentTier]
    DEPLOYMENT_TIER_LOCAL: _ClassVar[DeploymentTier]
    DEPLOYMENT_TIER_PUBLIC: _ClassVar[DeploymentTier]

class ConsentWeight(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    CONSENT_WEIGHT_UNSPECIFIED: _ClassVar[ConsentWeight]
    CONSENT_WEIGHT_NONE: _ClassVar[ConsentWeight]
    CONSENT_WEIGHT_LOW: _ClassVar[ConsentWeight]
    CONSENT_WEIGHT_HIGH: _ClassVar[ConsentWeight]

class SafetyFeedbackLabel(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    SAFETY_FEEDBACK_LABEL_UNSPECIFIED: _ClassVar[SafetyFeedbackLabel]
    SAFETY_FEEDBACK_LABEL_FALSE_POSITIVE: _ClassVar[SafetyFeedbackLabel]
    SAFETY_FEEDBACK_LABEL_CONFIRMED: _ClassVar[SafetyFeedbackLabel]
    SAFETY_FEEDBACK_LABEL_UNCERTAIN: _ClassVar[SafetyFeedbackLabel]
DEPLOYMENT_TIER_UNSPECIFIED: DeploymentTier
DEPLOYMENT_TIER_LOCAL: DeploymentTier
DEPLOYMENT_TIER_PUBLIC: DeploymentTier
CONSENT_WEIGHT_UNSPECIFIED: ConsentWeight
CONSENT_WEIGHT_NONE: ConsentWeight
CONSENT_WEIGHT_LOW: ConsentWeight
CONSENT_WEIGHT_HIGH: ConsentWeight
SAFETY_FEEDBACK_LABEL_UNSPECIFIED: SafetyFeedbackLabel
SAFETY_FEEDBACK_LABEL_FALSE_POSITIVE: SafetyFeedbackLabel
SAFETY_FEEDBACK_LABEL_CONFIRMED: SafetyFeedbackLabel
SAFETY_FEEDBACK_LABEL_UNCERTAIN: SafetyFeedbackLabel

class OpWeight(_message.Message):
    __slots__ = ("operation", "weight")
    OPERATION_FIELD_NUMBER: _ClassVar[int]
    WEIGHT_FIELD_NUMBER: _ClassVar[int]
    operation: str
    weight: ConsentWeight
    def __init__(self, operation: _Optional[str] = ..., weight: _Optional[_Union[ConsentWeight, str]] = ...) -> None: ...

class GetPolicyRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class SafetyPolicy(_message.Message):
    __slots__ = ("tier", "require_consent", "force_nsfw_scan", "require_provenance", "rate_limit_per_min", "op_weights", "summary", "consent_non_local")
    TIER_FIELD_NUMBER: _ClassVar[int]
    REQUIRE_CONSENT_FIELD_NUMBER: _ClassVar[int]
    FORCE_NSFW_SCAN_FIELD_NUMBER: _ClassVar[int]
    REQUIRE_PROVENANCE_FIELD_NUMBER: _ClassVar[int]
    RATE_LIMIT_PER_MIN_FIELD_NUMBER: _ClassVar[int]
    OP_WEIGHTS_FIELD_NUMBER: _ClassVar[int]
    SUMMARY_FIELD_NUMBER: _ClassVar[int]
    CONSENT_NON_LOCAL_FIELD_NUMBER: _ClassVar[int]
    tier: DeploymentTier
    require_consent: bool
    force_nsfw_scan: bool
    require_provenance: bool
    rate_limit_per_min: int
    op_weights: _containers.RepeatedCompositeFieldContainer[OpWeight]
    summary: str
    consent_non_local: bool
    def __init__(self, tier: _Optional[_Union[DeploymentTier, str]] = ..., require_consent: _Optional[bool] = ..., force_nsfw_scan: _Optional[bool] = ..., require_provenance: _Optional[bool] = ..., rate_limit_per_min: _Optional[int] = ..., op_weights: _Optional[_Iterable[_Union[OpWeight, _Mapping]]] = ..., summary: _Optional[str] = ..., consent_non_local: _Optional[bool] = ...) -> None: ...

class SafetyFeedbackCase(_message.Message):
    __slots__ = ("id", "job_id", "output_ref", "label", "action", "reason_code", "safety_review", "score", "operation", "model_id", "profile_name", "reviewer_version", "note", "actor", "recorded_at", "evidence_json", "finding_json")
    ID_FIELD_NUMBER: _ClassVar[int]
    JOB_ID_FIELD_NUMBER: _ClassVar[int]
    OUTPUT_REF_FIELD_NUMBER: _ClassVar[int]
    LABEL_FIELD_NUMBER: _ClassVar[int]
    ACTION_FIELD_NUMBER: _ClassVar[int]
    REASON_CODE_FIELD_NUMBER: _ClassVar[int]
    SAFETY_REVIEW_FIELD_NUMBER: _ClassVar[int]
    SCORE_FIELD_NUMBER: _ClassVar[int]
    OPERATION_FIELD_NUMBER: _ClassVar[int]
    MODEL_ID_FIELD_NUMBER: _ClassVar[int]
    PROFILE_NAME_FIELD_NUMBER: _ClassVar[int]
    REVIEWER_VERSION_FIELD_NUMBER: _ClassVar[int]
    NOTE_FIELD_NUMBER: _ClassVar[int]
    ACTOR_FIELD_NUMBER: _ClassVar[int]
    RECORDED_AT_FIELD_NUMBER: _ClassVar[int]
    EVIDENCE_JSON_FIELD_NUMBER: _ClassVar[int]
    FINDING_JSON_FIELD_NUMBER: _ClassVar[int]
    id: int
    job_id: str
    output_ref: str
    label: SafetyFeedbackLabel
    action: str
    reason_code: str
    safety_review: str
    score: float
    operation: str
    model_id: str
    profile_name: str
    reviewer_version: str
    note: str
    actor: str
    recorded_at: _timestamp_pb2.Timestamp
    evidence_json: str
    finding_json: str
    def __init__(self, id: _Optional[int] = ..., job_id: _Optional[str] = ..., output_ref: _Optional[str] = ..., label: _Optional[_Union[SafetyFeedbackLabel, str]] = ..., action: _Optional[str] = ..., reason_code: _Optional[str] = ..., safety_review: _Optional[str] = ..., score: _Optional[float] = ..., operation: _Optional[str] = ..., model_id: _Optional[str] = ..., profile_name: _Optional[str] = ..., reviewer_version: _Optional[str] = ..., note: _Optional[str] = ..., actor: _Optional[str] = ..., recorded_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., evidence_json: _Optional[str] = ..., finding_json: _Optional[str] = ...) -> None: ...

class RecordSafetyFeedbackRequest(_message.Message):
    __slots__ = ("job_id", "output_ref", "label", "note", "actor")
    JOB_ID_FIELD_NUMBER: _ClassVar[int]
    OUTPUT_REF_FIELD_NUMBER: _ClassVar[int]
    LABEL_FIELD_NUMBER: _ClassVar[int]
    NOTE_FIELD_NUMBER: _ClassVar[int]
    ACTOR_FIELD_NUMBER: _ClassVar[int]
    job_id: str
    output_ref: str
    label: SafetyFeedbackLabel
    note: str
    actor: str
    def __init__(self, job_id: _Optional[str] = ..., output_ref: _Optional[str] = ..., label: _Optional[_Union[SafetyFeedbackLabel, str]] = ..., note: _Optional[str] = ..., actor: _Optional[str] = ...) -> None: ...

class ClearSafetyFeedbackRequest(_message.Message):
    __slots__ = ("job_id", "output_ref")
    JOB_ID_FIELD_NUMBER: _ClassVar[int]
    OUTPUT_REF_FIELD_NUMBER: _ClassVar[int]
    job_id: str
    output_ref: str
    def __init__(self, job_id: _Optional[str] = ..., output_ref: _Optional[str] = ...) -> None: ...

class ClearSafetyFeedbackResponse(_message.Message):
    __slots__ = ("cleared",)
    CLEARED_FIELD_NUMBER: _ClassVar[int]
    cleared: bool
    def __init__(self, cleared: _Optional[bool] = ...) -> None: ...

class ListSafetyFeedbackRequest(_message.Message):
    __slots__ = ("label", "reason_code", "model_id", "operation", "limit", "offset", "job_id")
    LABEL_FIELD_NUMBER: _ClassVar[int]
    REASON_CODE_FIELD_NUMBER: _ClassVar[int]
    MODEL_ID_FIELD_NUMBER: _ClassVar[int]
    OPERATION_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    OFFSET_FIELD_NUMBER: _ClassVar[int]
    JOB_ID_FIELD_NUMBER: _ClassVar[int]
    label: SafetyFeedbackLabel
    reason_code: str
    model_id: str
    operation: str
    limit: int
    offset: int
    job_id: str
    def __init__(self, label: _Optional[_Union[SafetyFeedbackLabel, str]] = ..., reason_code: _Optional[str] = ..., model_id: _Optional[str] = ..., operation: _Optional[str] = ..., limit: _Optional[int] = ..., offset: _Optional[int] = ..., job_id: _Optional[str] = ...) -> None: ...

class ListSafetyFeedbackResponse(_message.Message):
    __slots__ = ("cases", "total")
    CASES_FIELD_NUMBER: _ClassVar[int]
    TOTAL_FIELD_NUMBER: _ClassVar[int]
    cases: _containers.RepeatedCompositeFieldContainer[SafetyFeedbackCase]
    total: int
    def __init__(self, cases: _Optional[_Iterable[_Union[SafetyFeedbackCase, _Mapping]]] = ..., total: _Optional[int] = ...) -> None: ...

class GetSafetyFeedbackStatsRequest(_message.Message):
    __slots__ = ("since",)
    SINCE_FIELD_NUMBER: _ClassVar[int]
    since: _timestamp_pb2.Timestamp
    def __init__(self, since: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class SafetyFeedbackLabelCount(_message.Message):
    __slots__ = ("label", "cases")
    LABEL_FIELD_NUMBER: _ClassVar[int]
    CASES_FIELD_NUMBER: _ClassVar[int]
    label: SafetyFeedbackLabel
    cases: int
    def __init__(self, label: _Optional[_Union[SafetyFeedbackLabel, str]] = ..., cases: _Optional[int] = ...) -> None: ...

class SafetyFeedbackReasonStat(_message.Message):
    __slots__ = ("reason_code", "cases", "false_positives", "confirmed", "false_positive_rate")
    REASON_CODE_FIELD_NUMBER: _ClassVar[int]
    CASES_FIELD_NUMBER: _ClassVar[int]
    FALSE_POSITIVES_FIELD_NUMBER: _ClassVar[int]
    CONFIRMED_FIELD_NUMBER: _ClassVar[int]
    FALSE_POSITIVE_RATE_FIELD_NUMBER: _ClassVar[int]
    reason_code: str
    cases: int
    false_positives: int
    confirmed: int
    false_positive_rate: float
    def __init__(self, reason_code: _Optional[str] = ..., cases: _Optional[int] = ..., false_positives: _Optional[int] = ..., confirmed: _Optional[int] = ..., false_positive_rate: _Optional[float] = ...) -> None: ...

class SafetyFeedbackProfileStat(_message.Message):
    __slots__ = ("profile_name", "cases", "false_positives", "confirmed", "false_positive_rate")
    PROFILE_NAME_FIELD_NUMBER: _ClassVar[int]
    CASES_FIELD_NUMBER: _ClassVar[int]
    FALSE_POSITIVES_FIELD_NUMBER: _ClassVar[int]
    CONFIRMED_FIELD_NUMBER: _ClassVar[int]
    FALSE_POSITIVE_RATE_FIELD_NUMBER: _ClassVar[int]
    profile_name: str
    cases: int
    false_positives: int
    confirmed: int
    false_positive_rate: float
    def __init__(self, profile_name: _Optional[str] = ..., cases: _Optional[int] = ..., false_positives: _Optional[int] = ..., confirmed: _Optional[int] = ..., false_positive_rate: _Optional[float] = ...) -> None: ...

class SafetyFeedbackStats(_message.Message):
    __slots__ = ("total", "false_positives", "confirmed", "uncertain", "false_positive_rate", "by_label", "by_reason", "by_profile", "since")
    TOTAL_FIELD_NUMBER: _ClassVar[int]
    FALSE_POSITIVES_FIELD_NUMBER: _ClassVar[int]
    CONFIRMED_FIELD_NUMBER: _ClassVar[int]
    UNCERTAIN_FIELD_NUMBER: _ClassVar[int]
    FALSE_POSITIVE_RATE_FIELD_NUMBER: _ClassVar[int]
    BY_LABEL_FIELD_NUMBER: _ClassVar[int]
    BY_REASON_FIELD_NUMBER: _ClassVar[int]
    BY_PROFILE_FIELD_NUMBER: _ClassVar[int]
    SINCE_FIELD_NUMBER: _ClassVar[int]
    total: int
    false_positives: int
    confirmed: int
    uncertain: int
    false_positive_rate: float
    by_label: _containers.RepeatedCompositeFieldContainer[SafetyFeedbackLabelCount]
    by_reason: _containers.RepeatedCompositeFieldContainer[SafetyFeedbackReasonStat]
    by_profile: _containers.RepeatedCompositeFieldContainer[SafetyFeedbackProfileStat]
    since: _timestamp_pb2.Timestamp
    def __init__(self, total: _Optional[int] = ..., false_positives: _Optional[int] = ..., confirmed: _Optional[int] = ..., uncertain: _Optional[int] = ..., false_positive_rate: _Optional[float] = ..., by_label: _Optional[_Iterable[_Union[SafetyFeedbackLabelCount, _Mapping]]] = ..., by_reason: _Optional[_Iterable[_Union[SafetyFeedbackReasonStat, _Mapping]]] = ..., by_profile: _Optional[_Iterable[_Union[SafetyFeedbackProfileStat, _Mapping]]] = ..., since: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class ExportSafetyCorpusRequest(_message.Message):
    __slots__ = ("since", "label", "limit")
    SINCE_FIELD_NUMBER: _ClassVar[int]
    LABEL_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    since: _timestamp_pb2.Timestamp
    label: SafetyFeedbackLabel
    limit: int
    def __init__(self, since: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., label: _Optional[_Union[SafetyFeedbackLabel, str]] = ..., limit: _Optional[int] = ...) -> None: ...

class SafetyCorpus(_message.Message):
    __slots__ = ("jsonl", "cases")
    JSONL_FIELD_NUMBER: _ClassVar[int]
    CASES_FIELD_NUMBER: _ClassVar[int]
    jsonl: str
    cases: int
    def __init__(self, jsonl: _Optional[str] = ..., cases: _Optional[int] = ...) -> None: ...

class QuarantinedOutput(_message.Message):
    __slots__ = ("id", "job_id", "original_ref", "reason_code", "safety_review", "score", "evidence_json", "finding_json", "mime", "created_at", "expires_at")
    ID_FIELD_NUMBER: _ClassVar[int]
    JOB_ID_FIELD_NUMBER: _ClassVar[int]
    ORIGINAL_REF_FIELD_NUMBER: _ClassVar[int]
    REASON_CODE_FIELD_NUMBER: _ClassVar[int]
    SAFETY_REVIEW_FIELD_NUMBER: _ClassVar[int]
    SCORE_FIELD_NUMBER: _ClassVar[int]
    EVIDENCE_JSON_FIELD_NUMBER: _ClassVar[int]
    FINDING_JSON_FIELD_NUMBER: _ClassVar[int]
    MIME_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_FIELD_NUMBER: _ClassVar[int]
    id: int
    job_id: str
    original_ref: str
    reason_code: str
    safety_review: str
    score: float
    evidence_json: str
    finding_json: str
    mime: str
    created_at: _timestamp_pb2.Timestamp
    expires_at: _timestamp_pb2.Timestamp
    def __init__(self, id: _Optional[int] = ..., job_id: _Optional[str] = ..., original_ref: _Optional[str] = ..., reason_code: _Optional[str] = ..., safety_review: _Optional[str] = ..., score: _Optional[float] = ..., evidence_json: _Optional[str] = ..., finding_json: _Optional[str] = ..., mime: _Optional[str] = ..., created_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., expires_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class ListQuarantinedOutputsRequest(_message.Message):
    __slots__ = ("limit", "offset")
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    OFFSET_FIELD_NUMBER: _ClassVar[int]
    limit: int
    offset: int
    def __init__(self, limit: _Optional[int] = ..., offset: _Optional[int] = ...) -> None: ...

class ListQuarantinedOutputsResponse(_message.Message):
    __slots__ = ("outputs", "total")
    OUTPUTS_FIELD_NUMBER: _ClassVar[int]
    TOTAL_FIELD_NUMBER: _ClassVar[int]
    outputs: _containers.RepeatedCompositeFieldContainer[QuarantinedOutput]
    total: int
    def __init__(self, outputs: _Optional[_Iterable[_Union[QuarantinedOutput, _Mapping]]] = ..., total: _Optional[int] = ...) -> None: ...
