from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class ScheduleTimes(_message.Message):
    __slots__ = ("local_times",)
    LOCAL_TIMES_FIELD_NUMBER: _ClassVar[int]
    local_times: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, local_times: _Optional[_Iterable[str]] = ...) -> None: ...

class Schedule(_message.Message):
    __slots__ = ("id", "revision", "product_revision_id", "dose", "dose_unit", "weekdays", "start_date", "end_date", "paused", "confirmed", "created_at", "local_times")
    ID_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    PRODUCT_REVISION_ID_FIELD_NUMBER: _ClassVar[int]
    DOSE_FIELD_NUMBER: _ClassVar[int]
    DOSE_UNIT_FIELD_NUMBER: _ClassVar[int]
    WEEKDAYS_FIELD_NUMBER: _ClassVar[int]
    START_DATE_FIELD_NUMBER: _ClassVar[int]
    END_DATE_FIELD_NUMBER: _ClassVar[int]
    PAUSED_FIELD_NUMBER: _ClassVar[int]
    CONFIRMED_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    LOCAL_TIMES_FIELD_NUMBER: _ClassVar[int]
    id: str
    revision: int
    product_revision_id: str
    dose: str
    dose_unit: str
    weekdays: _containers.RepeatedScalarFieldContainer[int]
    start_date: str
    end_date: str
    paused: bool
    confirmed: bool
    created_at: str
    local_times: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, id: _Optional[str] = ..., revision: _Optional[int] = ..., product_revision_id: _Optional[str] = ..., dose: _Optional[str] = ..., dose_unit: _Optional[str] = ..., weekdays: _Optional[_Iterable[int]] = ..., start_date: _Optional[str] = ..., end_date: _Optional[str] = ..., paused: _Optional[bool] = ..., confirmed: _Optional[bool] = ..., created_at: _Optional[str] = ..., local_times: _Optional[_Iterable[str]] = ...) -> None: ...

class ListSchedulesRequest(_message.Message):
    __slots__ = ("workspace_id",)
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    def __init__(self, workspace_id: _Optional[str] = ...) -> None: ...

class ListSchedulesResponse(_message.Message):
    __slots__ = ("schedules",)
    SCHEDULES_FIELD_NUMBER: _ClassVar[int]
    schedules: _containers.RepeatedCompositeFieldContainer[Schedule]
    def __init__(self, schedules: _Optional[_Iterable[_Union[Schedule, _Mapping]]] = ...) -> None: ...

class CreateScheduleRequest(_message.Message):
    __slots__ = ("workspace_id", "product_revision_id", "dose", "dose_unit", "weekdays", "start_date", "end_date", "confirmed", "local_times")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    PRODUCT_REVISION_ID_FIELD_NUMBER: _ClassVar[int]
    DOSE_FIELD_NUMBER: _ClassVar[int]
    DOSE_UNIT_FIELD_NUMBER: _ClassVar[int]
    WEEKDAYS_FIELD_NUMBER: _ClassVar[int]
    START_DATE_FIELD_NUMBER: _ClassVar[int]
    END_DATE_FIELD_NUMBER: _ClassVar[int]
    CONFIRMED_FIELD_NUMBER: _ClassVar[int]
    LOCAL_TIMES_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    product_revision_id: str
    dose: str
    dose_unit: str
    weekdays: _containers.RepeatedScalarFieldContainer[int]
    start_date: str
    end_date: str
    confirmed: bool
    local_times: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, workspace_id: _Optional[str] = ..., product_revision_id: _Optional[str] = ..., dose: _Optional[str] = ..., dose_unit: _Optional[str] = ..., weekdays: _Optional[_Iterable[int]] = ..., start_date: _Optional[str] = ..., end_date: _Optional[str] = ..., confirmed: _Optional[bool] = ..., local_times: _Optional[_Iterable[str]] = ...) -> None: ...

class CreateScheduleResponse(_message.Message):
    __slots__ = ("schedule",)
    SCHEDULE_FIELD_NUMBER: _ClassVar[int]
    schedule: Schedule
    def __init__(self, schedule: _Optional[_Union[Schedule, _Mapping]] = ...) -> None: ...

class UpdateScheduleRequest(_message.Message):
    __slots__ = ("workspace_id", "id", "expected_revision", "dose", "dose_unit", "weekdays", "start_date", "end_date", "paused", "confirmed", "product_revision_id", "times")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    ID_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    DOSE_FIELD_NUMBER: _ClassVar[int]
    DOSE_UNIT_FIELD_NUMBER: _ClassVar[int]
    WEEKDAYS_FIELD_NUMBER: _ClassVar[int]
    START_DATE_FIELD_NUMBER: _ClassVar[int]
    END_DATE_FIELD_NUMBER: _ClassVar[int]
    PAUSED_FIELD_NUMBER: _ClassVar[int]
    CONFIRMED_FIELD_NUMBER: _ClassVar[int]
    PRODUCT_REVISION_ID_FIELD_NUMBER: _ClassVar[int]
    TIMES_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    id: str
    expected_revision: int
    dose: str
    dose_unit: str
    weekdays: _containers.RepeatedScalarFieldContainer[int]
    start_date: str
    end_date: str
    paused: bool
    confirmed: bool
    product_revision_id: str
    times: ScheduleTimes
    def __init__(self, workspace_id: _Optional[str] = ..., id: _Optional[str] = ..., expected_revision: _Optional[int] = ..., dose: _Optional[str] = ..., dose_unit: _Optional[str] = ..., weekdays: _Optional[_Iterable[int]] = ..., start_date: _Optional[str] = ..., end_date: _Optional[str] = ..., paused: _Optional[bool] = ..., confirmed: _Optional[bool] = ..., product_revision_id: _Optional[str] = ..., times: _Optional[_Union[ScheduleTimes, _Mapping]] = ...) -> None: ...

class UpdateScheduleResponse(_message.Message):
    __slots__ = ("schedule",)
    SCHEDULE_FIELD_NUMBER: _ClassVar[int]
    schedule: Schedule
    def __init__(self, schedule: _Optional[_Union[Schedule, _Mapping]] = ...) -> None: ...

class GetScheduleRequest(_message.Message):
    __slots__ = ("workspace_id", "id", "revision")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    ID_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    id: str
    revision: int
    def __init__(self, workspace_id: _Optional[str] = ..., id: _Optional[str] = ..., revision: _Optional[int] = ...) -> None: ...

class GetScheduleResponse(_message.Message):
    __slots__ = ("schedule",)
    SCHEDULE_FIELD_NUMBER: _ClassVar[int]
    schedule: Schedule
    def __init__(self, schedule: _Optional[_Union[Schedule, _Mapping]] = ...) -> None: ...

class Intake(_message.Message):
    __slots__ = ("id", "date", "product_revision_id", "quantity", "unit", "schedule_id", "schedule_revision", "scheduled_local_time", "correction_of", "recorded_at")
    ID_FIELD_NUMBER: _ClassVar[int]
    DATE_FIELD_NUMBER: _ClassVar[int]
    PRODUCT_REVISION_ID_FIELD_NUMBER: _ClassVar[int]
    QUANTITY_FIELD_NUMBER: _ClassVar[int]
    UNIT_FIELD_NUMBER: _ClassVar[int]
    SCHEDULE_ID_FIELD_NUMBER: _ClassVar[int]
    SCHEDULE_REVISION_FIELD_NUMBER: _ClassVar[int]
    SCHEDULED_LOCAL_TIME_FIELD_NUMBER: _ClassVar[int]
    CORRECTION_OF_FIELD_NUMBER: _ClassVar[int]
    RECORDED_AT_FIELD_NUMBER: _ClassVar[int]
    id: str
    date: str
    product_revision_id: str
    quantity: str
    unit: str
    schedule_id: str
    schedule_revision: int
    scheduled_local_time: str
    correction_of: str
    recorded_at: str
    def __init__(self, id: _Optional[str] = ..., date: _Optional[str] = ..., product_revision_id: _Optional[str] = ..., quantity: _Optional[str] = ..., unit: _Optional[str] = ..., schedule_id: _Optional[str] = ..., schedule_revision: _Optional[int] = ..., scheduled_local_time: _Optional[str] = ..., correction_of: _Optional[str] = ..., recorded_at: _Optional[str] = ...) -> None: ...

class ListIntakesRequest(_message.Message):
    __slots__ = ("workspace_id",)
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    def __init__(self, workspace_id: _Optional[str] = ...) -> None: ...

class ListIntakesResponse(_message.Message):
    __slots__ = ("intakes",)
    INTAKES_FIELD_NUMBER: _ClassVar[int]
    intakes: _containers.RepeatedCompositeFieldContainer[Intake]
    def __init__(self, intakes: _Optional[_Iterable[_Union[Intake, _Mapping]]] = ...) -> None: ...

class RecordIntakeRequest(_message.Message):
    __slots__ = ("workspace_id", "id", "date", "product_revision_id", "quantity", "unit", "schedule_id", "schedule_revision", "scheduled_local_time", "correction_of")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    ID_FIELD_NUMBER: _ClassVar[int]
    DATE_FIELD_NUMBER: _ClassVar[int]
    PRODUCT_REVISION_ID_FIELD_NUMBER: _ClassVar[int]
    QUANTITY_FIELD_NUMBER: _ClassVar[int]
    UNIT_FIELD_NUMBER: _ClassVar[int]
    SCHEDULE_ID_FIELD_NUMBER: _ClassVar[int]
    SCHEDULE_REVISION_FIELD_NUMBER: _ClassVar[int]
    SCHEDULED_LOCAL_TIME_FIELD_NUMBER: _ClassVar[int]
    CORRECTION_OF_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    id: str
    date: str
    product_revision_id: str
    quantity: str
    unit: str
    schedule_id: str
    schedule_revision: int
    scheduled_local_time: str
    correction_of: str
    def __init__(self, workspace_id: _Optional[str] = ..., id: _Optional[str] = ..., date: _Optional[str] = ..., product_revision_id: _Optional[str] = ..., quantity: _Optional[str] = ..., unit: _Optional[str] = ..., schedule_id: _Optional[str] = ..., schedule_revision: _Optional[int] = ..., scheduled_local_time: _Optional[str] = ..., correction_of: _Optional[str] = ...) -> None: ...

class RecordIntakeResponse(_message.Message):
    __slots__ = ("intake",)
    INTAKE_FIELD_NUMBER: _ClassVar[int]
    intake: Intake
    def __init__(self, intake: _Optional[_Union[Intake, _Mapping]] = ...) -> None: ...
