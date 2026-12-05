import datetime

from audio_tools.v1.stt import stt_pb2 as _stt_pb2
from google.protobuf import timestamp_pb2 as _timestamp_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class RecordingJobStatus(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    RECORDING_JOB_STATUS_UNSPECIFIED: _ClassVar[RecordingJobStatus]
    RECORDING_JOB_STATUS_QUEUED: _ClassVar[RecordingJobStatus]
    RECORDING_JOB_STATUS_RUNNING: _ClassVar[RecordingJobStatus]
    RECORDING_JOB_STATUS_COMPLETED: _ClassVar[RecordingJobStatus]
    RECORDING_JOB_STATUS_FAILED: _ClassVar[RecordingJobStatus]
    RECORDING_JOB_STATUS_CANCELED: _ClassVar[RecordingJobStatus]
RECORDING_JOB_STATUS_UNSPECIFIED: RecordingJobStatus
RECORDING_JOB_STATUS_QUEUED: RecordingJobStatus
RECORDING_JOB_STATUS_RUNNING: RecordingJobStatus
RECORDING_JOB_STATUS_COMPLETED: RecordingJobStatus
RECORDING_JOB_STATUS_FAILED: RecordingJobStatus
RECORDING_JOB_STATUS_CANCELED: RecordingJobStatus

class SubmitRecordingJobRequest(_message.Message):
    __slots__ = ("request_key", "transcription", "local_model_id", "checkpointed", "sealed_upload_id")
    REQUEST_KEY_FIELD_NUMBER: _ClassVar[int]
    TRANSCRIPTION_FIELD_NUMBER: _ClassVar[int]
    LOCAL_MODEL_ID_FIELD_NUMBER: _ClassVar[int]
    CHECKPOINTED_FIELD_NUMBER: _ClassVar[int]
    SEALED_UPLOAD_ID_FIELD_NUMBER: _ClassVar[int]
    request_key: str
    transcription: _stt_pb2.TranscribeRequest
    local_model_id: str
    checkpointed: bool
    sealed_upload_id: str
    def __init__(self, request_key: _Optional[str] = ..., transcription: _Optional[_Union[_stt_pb2.TranscribeRequest, _Mapping]] = ..., local_model_id: _Optional[str] = ..., checkpointed: _Optional[bool] = ..., sealed_upload_id: _Optional[str] = ...) -> None: ...

class GetRecordingJobRequest(_message.Message):
    __slots__ = ("job_id",)
    JOB_ID_FIELD_NUMBER: _ClassVar[int]
    job_id: str
    def __init__(self, job_id: _Optional[str] = ...) -> None: ...

class CancelRecordingJobRequest(_message.Message):
    __slots__ = ("job_id",)
    JOB_ID_FIELD_NUMBER: _ClassVar[int]
    job_id: str
    def __init__(self, job_id: _Optional[str] = ...) -> None: ...

class RetryRecordingJobRequest(_message.Message):
    __slots__ = ("job_id",)
    JOB_ID_FIELD_NUMBER: _ClassVar[int]
    job_id: str
    def __init__(self, job_id: _Optional[str] = ...) -> None: ...

class ListRecordingJobsRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ListRecordingJobsResponse(_message.Message):
    __slots__ = ("jobs",)
    JOBS_FIELD_NUMBER: _ClassVar[int]
    jobs: _containers.RepeatedCompositeFieldContainer[RecordingJob]
    def __init__(self, jobs: _Optional[_Iterable[_Union[RecordingJob, _Mapping]]] = ...) -> None: ...

class RecordingJob(_message.Message):
    __slots__ = ("job_id", "local_model_id", "status", "attempt", "failure_code", "submitted_at", "updated_at", "result", "partial_result", "committed_samples", "checkpointed")
    JOB_ID_FIELD_NUMBER: _ClassVar[int]
    LOCAL_MODEL_ID_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    ATTEMPT_FIELD_NUMBER: _ClassVar[int]
    FAILURE_CODE_FIELD_NUMBER: _ClassVar[int]
    SUBMITTED_AT_FIELD_NUMBER: _ClassVar[int]
    UPDATED_AT_FIELD_NUMBER: _ClassVar[int]
    RESULT_FIELD_NUMBER: _ClassVar[int]
    PARTIAL_RESULT_FIELD_NUMBER: _ClassVar[int]
    COMMITTED_SAMPLES_FIELD_NUMBER: _ClassVar[int]
    CHECKPOINTED_FIELD_NUMBER: _ClassVar[int]
    job_id: str
    local_model_id: str
    status: RecordingJobStatus
    attempt: int
    failure_code: str
    submitted_at: _timestamp_pb2.Timestamp
    updated_at: _timestamp_pb2.Timestamp
    result: _stt_pb2.TranscribeResponse
    partial_result: _stt_pb2.TranscribeResponse
    committed_samples: int
    checkpointed: bool
    def __init__(self, job_id: _Optional[str] = ..., local_model_id: _Optional[str] = ..., status: _Optional[_Union[RecordingJobStatus, str]] = ..., attempt: _Optional[int] = ..., failure_code: _Optional[str] = ..., submitted_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., updated_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., result: _Optional[_Union[_stt_pb2.TranscribeResponse, _Mapping]] = ..., partial_result: _Optional[_Union[_stt_pb2.TranscribeResponse, _Mapping]] = ..., committed_samples: _Optional[int] = ..., checkpointed: _Optional[bool] = ...) -> None: ...
