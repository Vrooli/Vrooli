import datetime

from google.protobuf import timestamp_pb2 as _timestamp_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class InstanceState(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    INSTANCE_STATE_UNSPECIFIED: _ClassVar[InstanceState]
    INSTANCE_STATE_REQUESTED: _ClassVar[InstanceState]
    INSTANCE_STATE_CREATING: _ClassVar[InstanceState]
    INSTANCE_STATE_RUNNING: _ClassVar[InstanceState]
    INSTANCE_STATE_DRAINING: _ClassVar[InstanceState]
    INSTANCE_STATE_DESTROYED: _ClassVar[InstanceState]
    INSTANCE_STATE_ORPHANED: _ClassVar[InstanceState]
    INSTANCE_STATE_UNKNOWN: _ClassVar[InstanceState]

class EnrollmentState(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    ENROLLMENT_STATE_UNSPECIFIED: _ClassVar[EnrollmentState]
    ENROLLMENT_STATE_AWAITING_ENROLLMENT: _ClassVar[EnrollmentState]
    ENROLLMENT_STATE_ENROLLING: _ClassVar[EnrollmentState]
    ENROLLMENT_STATE_READY: _ClassVar[EnrollmentState]
    ENROLLMENT_STATE_BLOCKED: _ClassVar[EnrollmentState]
    ENROLLMENT_STATE_AMBIGUOUS: _ClassVar[EnrollmentState]

class ReleaseState(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    RELEASE_STATE_UNSPECIFIED: _ClassVar[ReleaseState]
    RELEASE_STATE_PENDING: _ClassVar[ReleaseState]
    RELEASE_STATE_RELEASED: _ClassVar[ReleaseState]
    RELEASE_STATE_REFUSED: _ClassVar[ReleaseState]
    RELEASE_STATE_FAILED: _ClassVar[ReleaseState]
    RELEASE_STATE_AMBIGUOUS: _ClassVar[ReleaseState]

class RenewalState(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    RENEWAL_STATE_UNSPECIFIED: _ClassVar[RenewalState]
    RENEWAL_STATE_PENDING: _ClassVar[RenewalState]
    RENEWAL_STATE_RENEWED: _ClassVar[RenewalState]
    RENEWAL_STATE_REFUSED: _ClassVar[RenewalState]
    RENEWAL_STATE_FAILED: _ClassVar[RenewalState]
    RENEWAL_STATE_AMBIGUOUS: _ClassVar[RenewalState]
INSTANCE_STATE_UNSPECIFIED: InstanceState
INSTANCE_STATE_REQUESTED: InstanceState
INSTANCE_STATE_CREATING: InstanceState
INSTANCE_STATE_RUNNING: InstanceState
INSTANCE_STATE_DRAINING: InstanceState
INSTANCE_STATE_DESTROYED: InstanceState
INSTANCE_STATE_ORPHANED: InstanceState
INSTANCE_STATE_UNKNOWN: InstanceState
ENROLLMENT_STATE_UNSPECIFIED: EnrollmentState
ENROLLMENT_STATE_AWAITING_ENROLLMENT: EnrollmentState
ENROLLMENT_STATE_ENROLLING: EnrollmentState
ENROLLMENT_STATE_READY: EnrollmentState
ENROLLMENT_STATE_BLOCKED: EnrollmentState
ENROLLMENT_STATE_AMBIGUOUS: EnrollmentState
RELEASE_STATE_UNSPECIFIED: ReleaseState
RELEASE_STATE_PENDING: ReleaseState
RELEASE_STATE_RELEASED: ReleaseState
RELEASE_STATE_REFUSED: ReleaseState
RELEASE_STATE_FAILED: ReleaseState
RELEASE_STATE_AMBIGUOUS: ReleaseState
RENEWAL_STATE_UNSPECIFIED: RenewalState
RENEWAL_STATE_PENDING: RenewalState
RENEWAL_STATE_RENEWED: RenewalState
RENEWAL_STATE_REFUSED: RenewalState
RENEWAL_STATE_FAILED: RenewalState
RENEWAL_STATE_AMBIGUOUS: RenewalState

class Instance(_message.Message):
    __slots__ = ("id", "provider", "provider_instance_id", "state", "region", "size", "image", "address", "bridge_machine_id", "tenant", "expires_at", "created_at", "running_at", "destroyed_at", "elapsed_cost", "remaining_seconds", "ssh_port", "ssh_user", "display_name", "spend_idempotency_key", "cores", "memory_bytes")
    ID_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_INSTANCE_ID_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    REGION_FIELD_NUMBER: _ClassVar[int]
    SIZE_FIELD_NUMBER: _ClassVar[int]
    IMAGE_FIELD_NUMBER: _ClassVar[int]
    ADDRESS_FIELD_NUMBER: _ClassVar[int]
    BRIDGE_MACHINE_ID_FIELD_NUMBER: _ClassVar[int]
    TENANT_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    RUNNING_AT_FIELD_NUMBER: _ClassVar[int]
    DESTROYED_AT_FIELD_NUMBER: _ClassVar[int]
    ELAPSED_COST_FIELD_NUMBER: _ClassVar[int]
    REMAINING_SECONDS_FIELD_NUMBER: _ClassVar[int]
    SSH_PORT_FIELD_NUMBER: _ClassVar[int]
    SSH_USER_FIELD_NUMBER: _ClassVar[int]
    DISPLAY_NAME_FIELD_NUMBER: _ClassVar[int]
    SPEND_IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    CORES_FIELD_NUMBER: _ClassVar[int]
    MEMORY_BYTES_FIELD_NUMBER: _ClassVar[int]
    id: str
    provider: str
    provider_instance_id: str
    state: InstanceState
    region: str
    size: str
    image: str
    address: str
    bridge_machine_id: str
    tenant: str
    expires_at: _timestamp_pb2.Timestamp
    created_at: _timestamp_pb2.Timestamp
    running_at: _timestamp_pb2.Timestamp
    destroyed_at: _timestamp_pb2.Timestamp
    elapsed_cost: float
    remaining_seconds: int
    ssh_port: int
    ssh_user: str
    display_name: str
    spend_idempotency_key: str
    cores: float
    memory_bytes: int
    def __init__(self, id: _Optional[str] = ..., provider: _Optional[str] = ..., provider_instance_id: _Optional[str] = ..., state: _Optional[_Union[InstanceState, str]] = ..., region: _Optional[str] = ..., size: _Optional[str] = ..., image: _Optional[str] = ..., address: _Optional[str] = ..., bridge_machine_id: _Optional[str] = ..., tenant: _Optional[str] = ..., expires_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., created_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., running_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., destroyed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., elapsed_cost: _Optional[float] = ..., remaining_seconds: _Optional[int] = ..., ssh_port: _Optional[int] = ..., ssh_user: _Optional[str] = ..., display_name: _Optional[str] = ..., spend_idempotency_key: _Optional[str] = ..., cores: _Optional[float] = ..., memory_bytes: _Optional[int] = ...) -> None: ...

class RequestInstanceRequest(_message.Message):
    __slots__ = ("idempotency_key", "provider", "region", "size", "image", "lifetime_seconds", "requested_by", "memory", "cpus", "ssh_user", "ssh_port", "profile", "ssh_authorized_key")
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_FIELD_NUMBER: _ClassVar[int]
    REGION_FIELD_NUMBER: _ClassVar[int]
    SIZE_FIELD_NUMBER: _ClassVar[int]
    IMAGE_FIELD_NUMBER: _ClassVar[int]
    LIFETIME_SECONDS_FIELD_NUMBER: _ClassVar[int]
    REQUESTED_BY_FIELD_NUMBER: _ClassVar[int]
    MEMORY_FIELD_NUMBER: _ClassVar[int]
    CPUS_FIELD_NUMBER: _ClassVar[int]
    SSH_USER_FIELD_NUMBER: _ClassVar[int]
    SSH_PORT_FIELD_NUMBER: _ClassVar[int]
    PROFILE_FIELD_NUMBER: _ClassVar[int]
    SSH_AUTHORIZED_KEY_FIELD_NUMBER: _ClassVar[int]
    idempotency_key: str
    provider: str
    region: str
    size: str
    image: str
    lifetime_seconds: int
    requested_by: str
    memory: str
    cpus: int
    ssh_user: str
    ssh_port: int
    profile: str
    ssh_authorized_key: str
    def __init__(self, idempotency_key: _Optional[str] = ..., provider: _Optional[str] = ..., region: _Optional[str] = ..., size: _Optional[str] = ..., image: _Optional[str] = ..., lifetime_seconds: _Optional[int] = ..., requested_by: _Optional[str] = ..., memory: _Optional[str] = ..., cpus: _Optional[int] = ..., ssh_user: _Optional[str] = ..., ssh_port: _Optional[int] = ..., profile: _Optional[str] = ..., ssh_authorized_key: _Optional[str] = ...) -> None: ...

class RequestInstanceResponse(_message.Message):
    __slots__ = ("instance",)
    INSTANCE_FIELD_NUMBER: _ClassVar[int]
    instance: Instance
    def __init__(self, instance: _Optional[_Union[Instance, _Mapping]] = ...) -> None: ...

class AcquireInstanceRequest(_message.Message):
    __slots__ = ("idempotency_key", "profile_id", "region", "lifetime_seconds")
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    PROFILE_ID_FIELD_NUMBER: _ClassVar[int]
    REGION_FIELD_NUMBER: _ClassVar[int]
    LIFETIME_SECONDS_FIELD_NUMBER: _ClassVar[int]
    idempotency_key: str
    profile_id: str
    region: str
    lifetime_seconds: int
    def __init__(self, idempotency_key: _Optional[str] = ..., profile_id: _Optional[str] = ..., region: _Optional[str] = ..., lifetime_seconds: _Optional[int] = ...) -> None: ...

class AcquireInstanceResponse(_message.Message):
    __slots__ = ("instance", "spend_receipt")
    INSTANCE_FIELD_NUMBER: _ClassVar[int]
    SPEND_RECEIPT_FIELD_NUMBER: _ClassVar[int]
    instance: Instance
    spend_receipt: SpendReceipt
    def __init__(self, instance: _Optional[_Union[Instance, _Mapping]] = ..., spend_receipt: _Optional[_Union[SpendReceipt, _Mapping]] = ...) -> None: ...

class GetAcquireReceiptRequest(_message.Message):
    __slots__ = ("idempotency_key",)
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    idempotency_key: str
    def __init__(self, idempotency_key: _Optional[str] = ...) -> None: ...

class GetAcquireReceiptResponse(_message.Message):
    __slots__ = ("instance", "spend_receipt", "state", "reason")
    INSTANCE_FIELD_NUMBER: _ClassVar[int]
    SPEND_RECEIPT_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    instance: Instance
    spend_receipt: SpendReceipt
    state: str
    reason: str
    def __init__(self, instance: _Optional[_Union[Instance, _Mapping]] = ..., spend_receipt: _Optional[_Union[SpendReceipt, _Mapping]] = ..., state: _Optional[str] = ..., reason: _Optional[str] = ...) -> None: ...

class EnrollInstanceRequest(_message.Message):
    __slots__ = ("idempotency_key", "acquisition_idempotency_key", "instance_id")
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    ACQUISITION_IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    INSTANCE_ID_FIELD_NUMBER: _ClassVar[int]
    idempotency_key: str
    acquisition_idempotency_key: str
    instance_id: str
    def __init__(self, idempotency_key: _Optional[str] = ..., acquisition_idempotency_key: _Optional[str] = ..., instance_id: _Optional[str] = ...) -> None: ...

class EnrollmentReceipt(_message.Message):
    __slots__ = ("idempotency_key", "acquisition_idempotency_key", "instance_id", "state", "bridge_machine_id", "bridge_operation_id", "reason", "created_at", "updated_at")
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    ACQUISITION_IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    INSTANCE_ID_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    BRIDGE_MACHINE_ID_FIELD_NUMBER: _ClassVar[int]
    BRIDGE_OPERATION_ID_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    UPDATED_AT_FIELD_NUMBER: _ClassVar[int]
    idempotency_key: str
    acquisition_idempotency_key: str
    instance_id: str
    state: EnrollmentState
    bridge_machine_id: str
    bridge_operation_id: str
    reason: str
    created_at: _timestamp_pb2.Timestamp
    updated_at: _timestamp_pb2.Timestamp
    def __init__(self, idempotency_key: _Optional[str] = ..., acquisition_idempotency_key: _Optional[str] = ..., instance_id: _Optional[str] = ..., state: _Optional[_Union[EnrollmentState, str]] = ..., bridge_machine_id: _Optional[str] = ..., bridge_operation_id: _Optional[str] = ..., reason: _Optional[str] = ..., created_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., updated_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class EnrollInstanceResponse(_message.Message):
    __slots__ = ("instance", "receipt")
    INSTANCE_FIELD_NUMBER: _ClassVar[int]
    RECEIPT_FIELD_NUMBER: _ClassVar[int]
    instance: Instance
    receipt: EnrollmentReceipt
    def __init__(self, instance: _Optional[_Union[Instance, _Mapping]] = ..., receipt: _Optional[_Union[EnrollmentReceipt, _Mapping]] = ...) -> None: ...

class GetEnrollmentReceiptRequest(_message.Message):
    __slots__ = ("idempotency_key",)
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    idempotency_key: str
    def __init__(self, idempotency_key: _Optional[str] = ...) -> None: ...

class GetEnrollmentReceiptResponse(_message.Message):
    __slots__ = ("receipt", "instance")
    RECEIPT_FIELD_NUMBER: _ClassVar[int]
    INSTANCE_FIELD_NUMBER: _ClassVar[int]
    receipt: EnrollmentReceipt
    instance: Instance
    def __init__(self, receipt: _Optional[_Union[EnrollmentReceipt, _Mapping]] = ..., instance: _Optional[_Union[Instance, _Mapping]] = ...) -> None: ...

class SpendReceipt(_message.Message):
    __slots__ = ("idempotency_key", "provider", "offer_id", "region", "size", "ipv4", "term", "currency", "server_minor_per_month", "ipv4_minor_per_month", "total_minor_per_month", "tax_basis", "source_url", "source_version", "observed_at", "expires_at", "quote_state", "quote_reason", "cap_currency", "cap_monthly_minor", "cap_tax_basis", "admission_decision", "admission_reason", "created_at", "request_state", "instance_id", "price_provenance_json", "price_provenance_fingerprint", "payer_reference")
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_FIELD_NUMBER: _ClassVar[int]
    OFFER_ID_FIELD_NUMBER: _ClassVar[int]
    REGION_FIELD_NUMBER: _ClassVar[int]
    SIZE_FIELD_NUMBER: _ClassVar[int]
    IPV4_FIELD_NUMBER: _ClassVar[int]
    TERM_FIELD_NUMBER: _ClassVar[int]
    CURRENCY_FIELD_NUMBER: _ClassVar[int]
    SERVER_MINOR_PER_MONTH_FIELD_NUMBER: _ClassVar[int]
    IPV4_MINOR_PER_MONTH_FIELD_NUMBER: _ClassVar[int]
    TOTAL_MINOR_PER_MONTH_FIELD_NUMBER: _ClassVar[int]
    TAX_BASIS_FIELD_NUMBER: _ClassVar[int]
    SOURCE_URL_FIELD_NUMBER: _ClassVar[int]
    SOURCE_VERSION_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_AT_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_FIELD_NUMBER: _ClassVar[int]
    QUOTE_STATE_FIELD_NUMBER: _ClassVar[int]
    QUOTE_REASON_FIELD_NUMBER: _ClassVar[int]
    CAP_CURRENCY_FIELD_NUMBER: _ClassVar[int]
    CAP_MONTHLY_MINOR_FIELD_NUMBER: _ClassVar[int]
    CAP_TAX_BASIS_FIELD_NUMBER: _ClassVar[int]
    ADMISSION_DECISION_FIELD_NUMBER: _ClassVar[int]
    ADMISSION_REASON_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    REQUEST_STATE_FIELD_NUMBER: _ClassVar[int]
    INSTANCE_ID_FIELD_NUMBER: _ClassVar[int]
    PRICE_PROVENANCE_JSON_FIELD_NUMBER: _ClassVar[int]
    PRICE_PROVENANCE_FINGERPRINT_FIELD_NUMBER: _ClassVar[int]
    PAYER_REFERENCE_FIELD_NUMBER: _ClassVar[int]
    idempotency_key: str
    provider: str
    offer_id: str
    region: str
    size: str
    ipv4: bool
    term: str
    currency: str
    server_minor_per_month: int
    ipv4_minor_per_month: int
    total_minor_per_month: int
    tax_basis: str
    source_url: str
    source_version: str
    observed_at: _timestamp_pb2.Timestamp
    expires_at: _timestamp_pb2.Timestamp
    quote_state: str
    quote_reason: str
    cap_currency: str
    cap_monthly_minor: int
    cap_tax_basis: str
    admission_decision: str
    admission_reason: str
    created_at: _timestamp_pb2.Timestamp
    request_state: str
    instance_id: str
    price_provenance_json: str
    price_provenance_fingerprint: str
    payer_reference: str
    def __init__(self, idempotency_key: _Optional[str] = ..., provider: _Optional[str] = ..., offer_id: _Optional[str] = ..., region: _Optional[str] = ..., size: _Optional[str] = ..., ipv4: _Optional[bool] = ..., term: _Optional[str] = ..., currency: _Optional[str] = ..., server_minor_per_month: _Optional[int] = ..., ipv4_minor_per_month: _Optional[int] = ..., total_minor_per_month: _Optional[int] = ..., tax_basis: _Optional[str] = ..., source_url: _Optional[str] = ..., source_version: _Optional[str] = ..., observed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., expires_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., quote_state: _Optional[str] = ..., quote_reason: _Optional[str] = ..., cap_currency: _Optional[str] = ..., cap_monthly_minor: _Optional[int] = ..., cap_tax_basis: _Optional[str] = ..., admission_decision: _Optional[str] = ..., admission_reason: _Optional[str] = ..., created_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., request_state: _Optional[str] = ..., instance_id: _Optional[str] = ..., price_provenance_json: _Optional[str] = ..., price_provenance_fingerprint: _Optional[str] = ..., payer_reference: _Optional[str] = ...) -> None: ...

class GetSpendReceiptRequest(_message.Message):
    __slots__ = ("idempotency_key",)
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    idempotency_key: str
    def __init__(self, idempotency_key: _Optional[str] = ...) -> None: ...

class GetSpendReceiptResponse(_message.Message):
    __slots__ = ("receipt",)
    RECEIPT_FIELD_NUMBER: _ClassVar[int]
    receipt: SpendReceipt
    def __init__(self, receipt: _Optional[_Union[SpendReceipt, _Mapping]] = ...) -> None: ...

class ListInstancesRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ListInstancesResponse(_message.Message):
    __slots__ = ("instances",)
    INSTANCES_FIELD_NUMBER: _ClassVar[int]
    instances: _containers.RepeatedCompositeFieldContainer[Instance]
    def __init__(self, instances: _Optional[_Iterable[_Union[Instance, _Mapping]]] = ...) -> None: ...

class GetInstanceRequest(_message.Message):
    __slots__ = ("id",)
    ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    def __init__(self, id: _Optional[str] = ...) -> None: ...

class GetInstanceResponse(_message.Message):
    __slots__ = ("instance", "release_receipt", "release_review")
    INSTANCE_FIELD_NUMBER: _ClassVar[int]
    RELEASE_RECEIPT_FIELD_NUMBER: _ClassVar[int]
    RELEASE_REVIEW_FIELD_NUMBER: _ClassVar[int]
    instance: Instance
    release_receipt: ReleaseReceipt
    release_review: str
    def __init__(self, instance: _Optional[_Union[Instance, _Mapping]] = ..., release_receipt: _Optional[_Union[ReleaseReceipt, _Mapping]] = ..., release_review: _Optional[str] = ...) -> None: ...

class DestroyInstanceRequest(_message.Message):
    __slots__ = ("id", "idempotency_key", "release_review")
    ID_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    RELEASE_REVIEW_FIELD_NUMBER: _ClassVar[int]
    id: str
    idempotency_key: str
    release_review: str
    def __init__(self, id: _Optional[str] = ..., idempotency_key: _Optional[str] = ..., release_review: _Optional[str] = ...) -> None: ...

class DestroyInstanceResponse(_message.Message):
    __slots__ = ("instance", "receipt")
    INSTANCE_FIELD_NUMBER: _ClassVar[int]
    RECEIPT_FIELD_NUMBER: _ClassVar[int]
    instance: Instance
    receipt: ReleaseReceipt
    def __init__(self, instance: _Optional[_Union[Instance, _Mapping]] = ..., receipt: _Optional[_Union[ReleaseReceipt, _Mapping]] = ...) -> None: ...

class ReleaseReceipt(_message.Message):
    __slots__ = ("idempotency_key", "owner", "instance_id", "provider", "provider_instance_id", "action", "state", "reason", "created_at", "updated_at")
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    OWNER_FIELD_NUMBER: _ClassVar[int]
    INSTANCE_ID_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_INSTANCE_ID_FIELD_NUMBER: _ClassVar[int]
    ACTION_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    UPDATED_AT_FIELD_NUMBER: _ClassVar[int]
    idempotency_key: str
    owner: str
    instance_id: str
    provider: str
    provider_instance_id: str
    action: str
    state: ReleaseState
    reason: str
    created_at: _timestamp_pb2.Timestamp
    updated_at: _timestamp_pb2.Timestamp
    def __init__(self, idempotency_key: _Optional[str] = ..., owner: _Optional[str] = ..., instance_id: _Optional[str] = ..., provider: _Optional[str] = ..., provider_instance_id: _Optional[str] = ..., action: _Optional[str] = ..., state: _Optional[_Union[ReleaseState, str]] = ..., reason: _Optional[str] = ..., created_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., updated_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class GetDestroyReceiptRequest(_message.Message):
    __slots__ = ("idempotency_key",)
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    idempotency_key: str
    def __init__(self, idempotency_key: _Optional[str] = ...) -> None: ...

class GetDestroyReceiptResponse(_message.Message):
    __slots__ = ("receipt", "instance")
    RECEIPT_FIELD_NUMBER: _ClassVar[int]
    INSTANCE_FIELD_NUMBER: _ClassVar[int]
    receipt: ReleaseReceipt
    instance: Instance
    def __init__(self, receipt: _Optional[_Union[ReleaseReceipt, _Mapping]] = ..., instance: _Optional[_Union[Instance, _Mapping]] = ...) -> None: ...

class RequestRenewalRequest(_message.Message):
    __slots__ = ("idempotency_key", "instance_id", "requested_until")
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    INSTANCE_ID_FIELD_NUMBER: _ClassVar[int]
    REQUESTED_UNTIL_FIELD_NUMBER: _ClassVar[int]
    idempotency_key: str
    instance_id: str
    requested_until: _timestamp_pb2.Timestamp
    def __init__(self, idempotency_key: _Optional[str] = ..., instance_id: _Optional[str] = ..., requested_until: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class RenewalReceipt(_message.Message):
    __slots__ = ("idempotency_key", "owner", "instance_id", "provider", "provider_instance_id", "prior_expires_at", "requested_until", "spend_idempotency_key", "quote_fingerprint", "state", "reason", "created_at", "updated_at")
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    OWNER_FIELD_NUMBER: _ClassVar[int]
    INSTANCE_ID_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_INSTANCE_ID_FIELD_NUMBER: _ClassVar[int]
    PRIOR_EXPIRES_AT_FIELD_NUMBER: _ClassVar[int]
    REQUESTED_UNTIL_FIELD_NUMBER: _ClassVar[int]
    SPEND_IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    QUOTE_FINGERPRINT_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    UPDATED_AT_FIELD_NUMBER: _ClassVar[int]
    idempotency_key: str
    owner: str
    instance_id: str
    provider: str
    provider_instance_id: str
    prior_expires_at: _timestamp_pb2.Timestamp
    requested_until: _timestamp_pb2.Timestamp
    spend_idempotency_key: str
    quote_fingerprint: str
    state: RenewalState
    reason: str
    created_at: _timestamp_pb2.Timestamp
    updated_at: _timestamp_pb2.Timestamp
    def __init__(self, idempotency_key: _Optional[str] = ..., owner: _Optional[str] = ..., instance_id: _Optional[str] = ..., provider: _Optional[str] = ..., provider_instance_id: _Optional[str] = ..., prior_expires_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., requested_until: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., spend_idempotency_key: _Optional[str] = ..., quote_fingerprint: _Optional[str] = ..., state: _Optional[_Union[RenewalState, str]] = ..., reason: _Optional[str] = ..., created_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., updated_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class RequestRenewalResponse(_message.Message):
    __slots__ = ("receipt",)
    RECEIPT_FIELD_NUMBER: _ClassVar[int]
    receipt: RenewalReceipt
    def __init__(self, receipt: _Optional[_Union[RenewalReceipt, _Mapping]] = ...) -> None: ...

class GetRenewalReceiptRequest(_message.Message):
    __slots__ = ("idempotency_key",)
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    idempotency_key: str
    def __init__(self, idempotency_key: _Optional[str] = ...) -> None: ...

class GetRenewalReceiptResponse(_message.Message):
    __slots__ = ("receipt",)
    RECEIPT_FIELD_NUMBER: _ClassVar[int]
    receipt: RenewalReceipt
    def __init__(self, receipt: _Optional[_Union[RenewalReceipt, _Mapping]] = ...) -> None: ...

class SnapshotInstanceRequest(_message.Message):
    __slots__ = ("id", "name")
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    id: str
    name: str
    def __init__(self, id: _Optional[str] = ..., name: _Optional[str] = ...) -> None: ...

class SnapshotInstanceResponse(_message.Message):
    __slots__ = ("instance",)
    INSTANCE_FIELD_NUMBER: _ClassVar[int]
    instance: Instance
    def __init__(self, instance: _Optional[_Union[Instance, _Mapping]] = ...) -> None: ...

class ResetInstanceRequest(_message.Message):
    __slots__ = ("id", "name")
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    id: str
    name: str
    def __init__(self, id: _Optional[str] = ..., name: _Optional[str] = ...) -> None: ...

class ResetInstanceResponse(_message.Message):
    __slots__ = ("instance",)
    INSTANCE_FIELD_NUMBER: _ClassVar[int]
    instance: Instance
    def __init__(self, instance: _Optional[_Union[Instance, _Mapping]] = ...) -> None: ...
