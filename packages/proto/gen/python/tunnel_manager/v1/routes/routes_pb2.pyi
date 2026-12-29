import datetime

from google.protobuf import timestamp_pb2 as _timestamp_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class Tier(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    TIER_UNSPECIFIED: _ClassVar[Tier]
    TIER_CORE: _ClassVar[Tier]
    TIER_LEASED: _ClassVar[Tier]

class RouteSource(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    ROUTE_SOURCE_UNSPECIFIED: _ClassVar[RouteSource]
    ROUTE_SOURCE_SCENARIO: _ClassVar[RouteSource]
    ROUTE_SOURCE_EXTERNAL: _ClassVar[RouteSource]

class PublicExposure(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    PUBLIC_EXPOSURE_UNSPECIFIED: _ClassVar[PublicExposure]
    PUBLIC_EXPOSURE_INHERIT: _ClassVar[PublicExposure]
    PUBLIC_EXPOSURE_ENABLED: _ClassVar[PublicExposure]
    PUBLIC_EXPOSURE_DISABLED: _ClassVar[PublicExposure]
TIER_UNSPECIFIED: Tier
TIER_CORE: Tier
TIER_LEASED: Tier
ROUTE_SOURCE_UNSPECIFIED: RouteSource
ROUTE_SOURCE_SCENARIO: RouteSource
ROUTE_SOURCE_EXTERNAL: RouteSource
PUBLIC_EXPOSURE_UNSPECIFIED: PublicExposure
PUBLIC_EXPOSURE_INHERIT: PublicExposure
PUBLIC_EXPOSURE_ENABLED: PublicExposure
PUBLIC_EXPOSURE_DISABLED: PublicExposure

class Route(_message.Message):
    __slots__ = ("id", "subdomain", "scenario", "domain", "local_port", "tier", "lease_id", "enabled", "health_path", "public_url", "created_at", "updated_at", "source", "service_target", "public_exposure")
    ID_FIELD_NUMBER: _ClassVar[int]
    SUBDOMAIN_FIELD_NUMBER: _ClassVar[int]
    SCENARIO_FIELD_NUMBER: _ClassVar[int]
    DOMAIN_FIELD_NUMBER: _ClassVar[int]
    LOCAL_PORT_FIELD_NUMBER: _ClassVar[int]
    TIER_FIELD_NUMBER: _ClassVar[int]
    LEASE_ID_FIELD_NUMBER: _ClassVar[int]
    ENABLED_FIELD_NUMBER: _ClassVar[int]
    HEALTH_PATH_FIELD_NUMBER: _ClassVar[int]
    PUBLIC_URL_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    UPDATED_AT_FIELD_NUMBER: _ClassVar[int]
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    SERVICE_TARGET_FIELD_NUMBER: _ClassVar[int]
    PUBLIC_EXPOSURE_FIELD_NUMBER: _ClassVar[int]
    id: str
    subdomain: str
    scenario: str
    domain: str
    local_port: int
    tier: Tier
    lease_id: str
    enabled: bool
    health_path: str
    public_url: str
    created_at: _timestamp_pb2.Timestamp
    updated_at: _timestamp_pb2.Timestamp
    source: RouteSource
    service_target: str
    public_exposure: PublicExposure
    def __init__(self, id: _Optional[str] = ..., subdomain: _Optional[str] = ..., scenario: _Optional[str] = ..., domain: _Optional[str] = ..., local_port: _Optional[int] = ..., tier: _Optional[_Union[Tier, str]] = ..., lease_id: _Optional[str] = ..., enabled: _Optional[bool] = ..., health_path: _Optional[str] = ..., public_url: _Optional[str] = ..., created_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., updated_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., source: _Optional[_Union[RouteSource, str]] = ..., service_target: _Optional[str] = ..., public_exposure: _Optional[_Union[PublicExposure, str]] = ...) -> None: ...

class ListRoutesRequest(_message.Message):
    __slots__ = ("tier", "include_available_apps")
    TIER_FIELD_NUMBER: _ClassVar[int]
    INCLUDE_AVAILABLE_APPS_FIELD_NUMBER: _ClassVar[int]
    tier: Tier
    include_available_apps: bool
    def __init__(self, tier: _Optional[_Union[Tier, str]] = ..., include_available_apps: _Optional[bool] = ...) -> None: ...

class ListRoutesResponse(_message.Message):
    __slots__ = ("routes", "available_apps")
    ROUTES_FIELD_NUMBER: _ClassVar[int]
    AVAILABLE_APPS_FIELD_NUMBER: _ClassVar[int]
    routes: _containers.RepeatedCompositeFieldContainer[Route]
    available_apps: _containers.RepeatedCompositeFieldContainer[AvailableApp]
    def __init__(self, routes: _Optional[_Iterable[_Union[Route, _Mapping]]] = ..., available_apps: _Optional[_Iterable[_Union[AvailableApp, _Mapping]]] = ...) -> None: ...

class AvailableApp(_message.Message):
    __slots__ = ("scenario", "name", "category", "local_port")
    SCENARIO_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    CATEGORY_FIELD_NUMBER: _ClassVar[int]
    LOCAL_PORT_FIELD_NUMBER: _ClassVar[int]
    scenario: str
    name: str
    category: str
    local_port: int
    def __init__(self, scenario: _Optional[str] = ..., name: _Optional[str] = ..., category: _Optional[str] = ..., local_port: _Optional[int] = ...) -> None: ...

class GetRouteRequest(_message.Message):
    __slots__ = ("id",)
    ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    def __init__(self, id: _Optional[str] = ...) -> None: ...

class GetRouteResponse(_message.Message):
    __slots__ = ("route",)
    ROUTE_FIELD_NUMBER: _ClassVar[int]
    route: Route
    def __init__(self, route: _Optional[_Union[Route, _Mapping]] = ...) -> None: ...

class CreateRouteRequest(_message.Message):
    __slots__ = ("subdomain", "scenario", "domain", "local_port", "tier", "lease_id", "health_path", "enabled", "source", "service_target", "public_exposure")
    SUBDOMAIN_FIELD_NUMBER: _ClassVar[int]
    SCENARIO_FIELD_NUMBER: _ClassVar[int]
    DOMAIN_FIELD_NUMBER: _ClassVar[int]
    LOCAL_PORT_FIELD_NUMBER: _ClassVar[int]
    TIER_FIELD_NUMBER: _ClassVar[int]
    LEASE_ID_FIELD_NUMBER: _ClassVar[int]
    HEALTH_PATH_FIELD_NUMBER: _ClassVar[int]
    ENABLED_FIELD_NUMBER: _ClassVar[int]
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    SERVICE_TARGET_FIELD_NUMBER: _ClassVar[int]
    PUBLIC_EXPOSURE_FIELD_NUMBER: _ClassVar[int]
    subdomain: str
    scenario: str
    domain: str
    local_port: int
    tier: Tier
    lease_id: str
    health_path: str
    enabled: bool
    source: RouteSource
    service_target: str
    public_exposure: PublicExposure
    def __init__(self, subdomain: _Optional[str] = ..., scenario: _Optional[str] = ..., domain: _Optional[str] = ..., local_port: _Optional[int] = ..., tier: _Optional[_Union[Tier, str]] = ..., lease_id: _Optional[str] = ..., health_path: _Optional[str] = ..., enabled: _Optional[bool] = ..., source: _Optional[_Union[RouteSource, str]] = ..., service_target: _Optional[str] = ..., public_exposure: _Optional[_Union[PublicExposure, str]] = ...) -> None: ...

class CreateRouteResponse(_message.Message):
    __slots__ = ("route",)
    ROUTE_FIELD_NUMBER: _ClassVar[int]
    route: Route
    def __init__(self, route: _Optional[_Union[Route, _Mapping]] = ...) -> None: ...

class UpdateRouteRequest(_message.Message):
    __slots__ = ("id", "subdomain", "scenario", "domain", "local_port", "tier", "health_path", "enabled", "source", "service_target", "public_exposure", "expected_updated_at")
    ID_FIELD_NUMBER: _ClassVar[int]
    SUBDOMAIN_FIELD_NUMBER: _ClassVar[int]
    SCENARIO_FIELD_NUMBER: _ClassVar[int]
    DOMAIN_FIELD_NUMBER: _ClassVar[int]
    LOCAL_PORT_FIELD_NUMBER: _ClassVar[int]
    TIER_FIELD_NUMBER: _ClassVar[int]
    HEALTH_PATH_FIELD_NUMBER: _ClassVar[int]
    ENABLED_FIELD_NUMBER: _ClassVar[int]
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    SERVICE_TARGET_FIELD_NUMBER: _ClassVar[int]
    PUBLIC_EXPOSURE_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_UPDATED_AT_FIELD_NUMBER: _ClassVar[int]
    id: str
    subdomain: str
    scenario: str
    domain: str
    local_port: int
    tier: Tier
    health_path: str
    enabled: bool
    source: RouteSource
    service_target: str
    public_exposure: PublicExposure
    expected_updated_at: _timestamp_pb2.Timestamp
    def __init__(self, id: _Optional[str] = ..., subdomain: _Optional[str] = ..., scenario: _Optional[str] = ..., domain: _Optional[str] = ..., local_port: _Optional[int] = ..., tier: _Optional[_Union[Tier, str]] = ..., health_path: _Optional[str] = ..., enabled: _Optional[bool] = ..., source: _Optional[_Union[RouteSource, str]] = ..., service_target: _Optional[str] = ..., public_exposure: _Optional[_Union[PublicExposure, str]] = ..., expected_updated_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class UpdateRouteResponse(_message.Message):
    __slots__ = ("route",)
    ROUTE_FIELD_NUMBER: _ClassVar[int]
    route: Route
    def __init__(self, route: _Optional[_Union[Route, _Mapping]] = ...) -> None: ...

class DeleteRouteRequest(_message.Message):
    __slots__ = ("id",)
    ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    def __init__(self, id: _Optional[str] = ...) -> None: ...

class DeleteRouteResponse(_message.Message):
    __slots__ = ("deleted",)
    DELETED_FIELD_NUMBER: _ClassVar[int]
    deleted: bool
    def __init__(self, deleted: _Optional[bool] = ...) -> None: ...
