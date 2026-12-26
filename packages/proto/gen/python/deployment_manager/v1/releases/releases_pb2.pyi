import datetime

from deployment_manager.v1.releases import contracts_pb2 as _contracts_pb2
from test_genie.v1.validation import validation_pb2 as _validation_pb2
from google.protobuf import duration_pb2 as _duration_pb2
from buf.validate import validate_pb2 as _validate_pb2
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class StartCandidateQualificationRequest(_message.Message):
    __slots__ = ("candidate_id", "candidate_intent_id")
    CANDIDATE_ID_FIELD_NUMBER: _ClassVar[int]
    CANDIDATE_INTENT_ID_FIELD_NUMBER: _ClassVar[int]
    candidate_id: str
    candidate_intent_id: str
    def __init__(self, candidate_id: _Optional[str] = ..., candidate_intent_id: _Optional[str] = ...) -> None: ...

class StartCandidateQualificationResponse(_message.Message):
    __slots__ = ("candidate_id", "candidate_intent_id", "receipt")
    CANDIDATE_ID_FIELD_NUMBER: _ClassVar[int]
    CANDIDATE_INTENT_ID_FIELD_NUMBER: _ClassVar[int]
    RECEIPT_FIELD_NUMBER: _ClassVar[int]
    candidate_id: str
    candidate_intent_id: str
    receipt: _validation_pb2.ValidationReceipt
    def __init__(self, candidate_id: _Optional[str] = ..., candidate_intent_id: _Optional[str] = ..., receipt: _Optional[_Union[_validation_pb2.ValidationReceipt, _Mapping]] = ...) -> None: ...

class GetCandidateQualificationRequest(_message.Message):
    __slots__ = ("receipt_id",)
    RECEIPT_ID_FIELD_NUMBER: _ClassVar[int]
    receipt_id: str
    def __init__(self, receipt_id: _Optional[str] = ...) -> None: ...

class GetCandidateQualificationResponse(_message.Message):
    __slots__ = ("receipt",)
    RECEIPT_FIELD_NUMBER: _ClassVar[int]
    receipt: _validation_pb2.ValidationReceipt
    def __init__(self, receipt: _Optional[_Union[_validation_pb2.ValidationReceipt, _Mapping]] = ...) -> None: ...

class WaitCandidateQualificationRequest(_message.Message):
    __slots__ = ("receipt_id", "wait_id", "timeout", "after_revision")
    RECEIPT_ID_FIELD_NUMBER: _ClassVar[int]
    WAIT_ID_FIELD_NUMBER: _ClassVar[int]
    TIMEOUT_FIELD_NUMBER: _ClassVar[int]
    AFTER_REVISION_FIELD_NUMBER: _ClassVar[int]
    receipt_id: str
    wait_id: str
    timeout: _duration_pb2.Duration
    after_revision: int
    def __init__(self, receipt_id: _Optional[str] = ..., wait_id: _Optional[str] = ..., timeout: _Optional[_Union[datetime.timedelta, _duration_pb2.Duration, _Mapping]] = ..., after_revision: _Optional[int] = ...) -> None: ...

class WaitCandidateQualificationResponse(_message.Message):
    __slots__ = ("receipt", "timed_out", "wait_cancelled")
    RECEIPT_FIELD_NUMBER: _ClassVar[int]
    TIMED_OUT_FIELD_NUMBER: _ClassVar[int]
    WAIT_CANCELLED_FIELD_NUMBER: _ClassVar[int]
    receipt: _validation_pb2.ValidationReceipt
    timed_out: bool
    wait_cancelled: bool
    def __init__(self, receipt: _Optional[_Union[_validation_pb2.ValidationReceipt, _Mapping]] = ..., timed_out: _Optional[bool] = ..., wait_cancelled: _Optional[bool] = ...) -> None: ...

class RegisterCandidateRequest(_message.Message):
    __slots__ = ("candidate",)
    CANDIDATE_FIELD_NUMBER: _ClassVar[int]
    candidate: _contracts_pb2.Candidate
    def __init__(self, candidate: _Optional[_Union[_contracts_pb2.Candidate, _Mapping]] = ...) -> None: ...

class RegisterCandidateResponse(_message.Message):
    __slots__ = ("candidate",)
    CANDIDATE_FIELD_NUMBER: _ClassVar[int]
    candidate: _contracts_pb2.CandidateRecord
    def __init__(self, candidate: _Optional[_Union[_contracts_pb2.CandidateRecord, _Mapping]] = ...) -> None: ...

class CreateCandidateIntentRequest(_message.Message):
    __slots__ = ("intent",)
    INTENT_FIELD_NUMBER: _ClassVar[int]
    intent: _contracts_pb2.CandidateIntent
    def __init__(self, intent: _Optional[_Union[_contracts_pb2.CandidateIntent, _Mapping]] = ...) -> None: ...

class CreateCandidateIntentResponse(_message.Message):
    __slots__ = ("candidate_intent", "candidate")
    CANDIDATE_INTENT_FIELD_NUMBER: _ClassVar[int]
    CANDIDATE_FIELD_NUMBER: _ClassVar[int]
    candidate_intent: _contracts_pb2.CandidateIntentRecord
    candidate: _contracts_pb2.CandidateRecord
    def __init__(self, candidate_intent: _Optional[_Union[_contracts_pb2.CandidateIntentRecord, _Mapping]] = ..., candidate: _Optional[_Union[_contracts_pb2.CandidateRecord, _Mapping]] = ...) -> None: ...

class GetCandidateIntentRequest(_message.Message):
    __slots__ = ("candidate_intent_id",)
    CANDIDATE_INTENT_ID_FIELD_NUMBER: _ClassVar[int]
    candidate_intent_id: str
    def __init__(self, candidate_intent_id: _Optional[str] = ...) -> None: ...

class GetCandidateIntentResponse(_message.Message):
    __slots__ = ("candidate_intent",)
    CANDIDATE_INTENT_FIELD_NUMBER: _ClassVar[int]
    candidate_intent: _contracts_pb2.CandidateIntentRecord
    def __init__(self, candidate_intent: _Optional[_Union[_contracts_pb2.CandidateIntentRecord, _Mapping]] = ...) -> None: ...

class GetCandidatePreparationContextRequest(_message.Message):
    __slots__ = ("profile_id",)
    PROFILE_ID_FIELD_NUMBER: _ClassVar[int]
    profile_id: str
    def __init__(self, profile_id: _Optional[str] = ...) -> None: ...

class GetCandidatePreparationContextResponse(_message.Message):
    __slots__ = ("context",)
    CONTEXT_FIELD_NUMBER: _ClassVar[int]
    context: _contracts_pb2.CandidatePreparationContext
    def __init__(self, context: _Optional[_Union[_contracts_pb2.CandidatePreparationContext, _Mapping]] = ...) -> None: ...

class RegisterDestinationRevisionRequest(_message.Message):
    __slots__ = ("revision",)
    REVISION_FIELD_NUMBER: _ClassVar[int]
    revision: _contracts_pb2.DestinationRevision
    def __init__(self, revision: _Optional[_Union[_contracts_pb2.DestinationRevision, _Mapping]] = ...) -> None: ...

class RegisterDestinationRevisionResponse(_message.Message):
    __slots__ = ("destination",)
    DESTINATION_FIELD_NUMBER: _ClassVar[int]
    destination: _contracts_pb2.DestinationRevisionRecord
    def __init__(self, destination: _Optional[_Union[_contracts_pb2.DestinationRevisionRecord, _Mapping]] = ...) -> None: ...

class RecordClientUpdateReceiptRequest(_message.Message):
    __slots__ = ("release_id", "receipt")
    RELEASE_ID_FIELD_NUMBER: _ClassVar[int]
    RECEIPT_FIELD_NUMBER: _ClassVar[int]
    release_id: str
    receipt: _contracts_pb2.ClientUpdateReceipt
    def __init__(self, release_id: _Optional[str] = ..., receipt: _Optional[_Union[_contracts_pb2.ClientUpdateReceipt, _Mapping]] = ...) -> None: ...

class RecordClientUpdateReceiptResponse(_message.Message):
    __slots__ = ("release_id", "accepted")
    RELEASE_ID_FIELD_NUMBER: _ClassVar[int]
    ACCEPTED_FIELD_NUMBER: _ClassVar[int]
    release_id: str
    accepted: bool
    def __init__(self, release_id: _Optional[str] = ..., accepted: _Optional[bool] = ...) -> None: ...
