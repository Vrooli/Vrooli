from google.protobuf import field_mask_pb2 as _field_mask_pb2
from google.protobuf import struct_pb2 as _struct_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class ObjectiveDeclaration(_message.Message):
    __slots__ = ("id", "role", "coverage", "note", "acknowledged_revision")
    ID_FIELD_NUMBER: _ClassVar[int]
    ROLE_FIELD_NUMBER: _ClassVar[int]
    COVERAGE_FIELD_NUMBER: _ClassVar[int]
    NOTE_FIELD_NUMBER: _ClassVar[int]
    ACKNOWLEDGED_REVISION_FIELD_NUMBER: _ClassVar[int]
    id: str
    role: str
    coverage: str
    note: str
    acknowledged_revision: str
    def __init__(self, id: _Optional[str] = ..., role: _Optional[str] = ..., coverage: _Optional[str] = ..., note: _Optional[str] = ..., acknowledged_revision: _Optional[str] = ...) -> None: ...

class Team(_message.Message):
    __slots__ = ("id", "display_name", "mission", "enabled", "runtime", "coordination", "execution", "operating_contract", "validation_findings", "member_count", "created_at", "updated_at", "purpose", "lifetime", "effort_refs", "objectives_served", "archived", "managed_team_ids", "managed_by_team_ids", "home_path")
    ID_FIELD_NUMBER: _ClassVar[int]
    DISPLAY_NAME_FIELD_NUMBER: _ClassVar[int]
    MISSION_FIELD_NUMBER: _ClassVar[int]
    ENABLED_FIELD_NUMBER: _ClassVar[int]
    RUNTIME_FIELD_NUMBER: _ClassVar[int]
    COORDINATION_FIELD_NUMBER: _ClassVar[int]
    EXECUTION_FIELD_NUMBER: _ClassVar[int]
    OPERATING_CONTRACT_FIELD_NUMBER: _ClassVar[int]
    VALIDATION_FINDINGS_FIELD_NUMBER: _ClassVar[int]
    MEMBER_COUNT_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    UPDATED_AT_FIELD_NUMBER: _ClassVar[int]
    PURPOSE_FIELD_NUMBER: _ClassVar[int]
    LIFETIME_FIELD_NUMBER: _ClassVar[int]
    EFFORT_REFS_FIELD_NUMBER: _ClassVar[int]
    OBJECTIVES_SERVED_FIELD_NUMBER: _ClassVar[int]
    ARCHIVED_FIELD_NUMBER: _ClassVar[int]
    MANAGED_TEAM_IDS_FIELD_NUMBER: _ClassVar[int]
    MANAGED_BY_TEAM_IDS_FIELD_NUMBER: _ClassVar[int]
    HOME_PATH_FIELD_NUMBER: _ClassVar[int]
    id: str
    display_name: str
    mission: str
    enabled: bool
    runtime: _struct_pb2.Struct
    coordination: _struct_pb2.Struct
    execution: _struct_pb2.Struct
    operating_contract: _struct_pb2.Struct
    validation_findings: _containers.RepeatedCompositeFieldContainer[_struct_pb2.Struct]
    member_count: int
    created_at: str
    updated_at: str
    purpose: str
    lifetime: str
    effort_refs: _containers.RepeatedScalarFieldContainer[str]
    objectives_served: _containers.RepeatedCompositeFieldContainer[ObjectiveDeclaration]
    archived: bool
    managed_team_ids: _containers.RepeatedScalarFieldContainer[str]
    managed_by_team_ids: _containers.RepeatedScalarFieldContainer[str]
    home_path: str
    def __init__(self, id: _Optional[str] = ..., display_name: _Optional[str] = ..., mission: _Optional[str] = ..., enabled: _Optional[bool] = ..., runtime: _Optional[_Union[_struct_pb2.Struct, _Mapping]] = ..., coordination: _Optional[_Union[_struct_pb2.Struct, _Mapping]] = ..., execution: _Optional[_Union[_struct_pb2.Struct, _Mapping]] = ..., operating_contract: _Optional[_Union[_struct_pb2.Struct, _Mapping]] = ..., validation_findings: _Optional[_Iterable[_Union[_struct_pb2.Struct, _Mapping]]] = ..., member_count: _Optional[int] = ..., created_at: _Optional[str] = ..., updated_at: _Optional[str] = ..., purpose: _Optional[str] = ..., lifetime: _Optional[str] = ..., effort_refs: _Optional[_Iterable[str]] = ..., objectives_served: _Optional[_Iterable[_Union[ObjectiveDeclaration, _Mapping]]] = ..., archived: _Optional[bool] = ..., managed_team_ids: _Optional[_Iterable[str]] = ..., managed_by_team_ids: _Optional[_Iterable[str]] = ..., home_path: _Optional[str] = ...) -> None: ...

class Role(_message.Message):
    __slots__ = ("id", "name", "description")
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    id: str
    name: str
    description: str
    def __init__(self, id: _Optional[str] = ..., name: _Optional[str] = ..., description: _Optional[str] = ...) -> None: ...

class Member(_message.Message):
    __slots__ = ("agent_id", "display_name", "roles", "status")
    AGENT_ID_FIELD_NUMBER: _ClassVar[int]
    DISPLAY_NAME_FIELD_NUMBER: _ClassVar[int]
    ROLES_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    agent_id: str
    display_name: str
    roles: _containers.RepeatedScalarFieldContainer[str]
    status: str
    def __init__(self, agent_id: _Optional[str] = ..., display_name: _Optional[str] = ..., roles: _Optional[_Iterable[str]] = ..., status: _Optional[str] = ...) -> None: ...

class TeamDetails(_message.Message):
    __slots__ = ("id", "display_name", "mission", "enabled", "runtime", "coordination", "execution", "operating_contract", "validation_findings", "member_count", "created_at", "updated_at", "roles", "members", "purpose", "lifetime", "effort_refs", "objectives_served", "archived", "managed_team_ids", "managed_by_team_ids", "home_path", "management_authorized", "revision")
    ID_FIELD_NUMBER: _ClassVar[int]
    DISPLAY_NAME_FIELD_NUMBER: _ClassVar[int]
    MISSION_FIELD_NUMBER: _ClassVar[int]
    ENABLED_FIELD_NUMBER: _ClassVar[int]
    RUNTIME_FIELD_NUMBER: _ClassVar[int]
    COORDINATION_FIELD_NUMBER: _ClassVar[int]
    EXECUTION_FIELD_NUMBER: _ClassVar[int]
    OPERATING_CONTRACT_FIELD_NUMBER: _ClassVar[int]
    VALIDATION_FINDINGS_FIELD_NUMBER: _ClassVar[int]
    MEMBER_COUNT_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    UPDATED_AT_FIELD_NUMBER: _ClassVar[int]
    ROLES_FIELD_NUMBER: _ClassVar[int]
    MEMBERS_FIELD_NUMBER: _ClassVar[int]
    PURPOSE_FIELD_NUMBER: _ClassVar[int]
    LIFETIME_FIELD_NUMBER: _ClassVar[int]
    EFFORT_REFS_FIELD_NUMBER: _ClassVar[int]
    OBJECTIVES_SERVED_FIELD_NUMBER: _ClassVar[int]
    ARCHIVED_FIELD_NUMBER: _ClassVar[int]
    MANAGED_TEAM_IDS_FIELD_NUMBER: _ClassVar[int]
    MANAGED_BY_TEAM_IDS_FIELD_NUMBER: _ClassVar[int]
    HOME_PATH_FIELD_NUMBER: _ClassVar[int]
    MANAGEMENT_AUTHORIZED_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    id: str
    display_name: str
    mission: str
    enabled: bool
    runtime: _struct_pb2.Struct
    coordination: _struct_pb2.Struct
    execution: _struct_pb2.Struct
    operating_contract: _struct_pb2.Struct
    validation_findings: _containers.RepeatedCompositeFieldContainer[_struct_pb2.Struct]
    member_count: int
    created_at: str
    updated_at: str
    roles: _containers.RepeatedCompositeFieldContainer[Role]
    members: _containers.RepeatedCompositeFieldContainer[Member]
    purpose: str
    lifetime: str
    effort_refs: _containers.RepeatedScalarFieldContainer[str]
    objectives_served: _containers.RepeatedCompositeFieldContainer[ObjectiveDeclaration]
    archived: bool
    managed_team_ids: _containers.RepeatedScalarFieldContainer[str]
    managed_by_team_ids: _containers.RepeatedScalarFieldContainer[str]
    home_path: str
    management_authorized: bool
    revision: int
    def __init__(self, id: _Optional[str] = ..., display_name: _Optional[str] = ..., mission: _Optional[str] = ..., enabled: _Optional[bool] = ..., runtime: _Optional[_Union[_struct_pb2.Struct, _Mapping]] = ..., coordination: _Optional[_Union[_struct_pb2.Struct, _Mapping]] = ..., execution: _Optional[_Union[_struct_pb2.Struct, _Mapping]] = ..., operating_contract: _Optional[_Union[_struct_pb2.Struct, _Mapping]] = ..., validation_findings: _Optional[_Iterable[_Union[_struct_pb2.Struct, _Mapping]]] = ..., member_count: _Optional[int] = ..., created_at: _Optional[str] = ..., updated_at: _Optional[str] = ..., roles: _Optional[_Iterable[_Union[Role, _Mapping]]] = ..., members: _Optional[_Iterable[_Union[Member, _Mapping]]] = ..., purpose: _Optional[str] = ..., lifetime: _Optional[str] = ..., effort_refs: _Optional[_Iterable[str]] = ..., objectives_served: _Optional[_Iterable[_Union[ObjectiveDeclaration, _Mapping]]] = ..., archived: _Optional[bool] = ..., managed_team_ids: _Optional[_Iterable[str]] = ..., managed_by_team_ids: _Optional[_Iterable[str]] = ..., home_path: _Optional[str] = ..., management_authorized: _Optional[bool] = ..., revision: _Optional[int] = ...) -> None: ...

class TeamInput(_message.Message):
    __slots__ = ("id", "display_name", "mission", "enabled", "runtime", "coordination", "execution", "operating_contract", "purpose", "lifetime", "effort_refs", "archived", "home_path")
    ID_FIELD_NUMBER: _ClassVar[int]
    DISPLAY_NAME_FIELD_NUMBER: _ClassVar[int]
    MISSION_FIELD_NUMBER: _ClassVar[int]
    ENABLED_FIELD_NUMBER: _ClassVar[int]
    RUNTIME_FIELD_NUMBER: _ClassVar[int]
    COORDINATION_FIELD_NUMBER: _ClassVar[int]
    EXECUTION_FIELD_NUMBER: _ClassVar[int]
    OPERATING_CONTRACT_FIELD_NUMBER: _ClassVar[int]
    PURPOSE_FIELD_NUMBER: _ClassVar[int]
    LIFETIME_FIELD_NUMBER: _ClassVar[int]
    EFFORT_REFS_FIELD_NUMBER: _ClassVar[int]
    ARCHIVED_FIELD_NUMBER: _ClassVar[int]
    HOME_PATH_FIELD_NUMBER: _ClassVar[int]
    id: str
    display_name: str
    mission: str
    enabled: bool
    runtime: _struct_pb2.Struct
    coordination: _struct_pb2.Struct
    execution: _struct_pb2.Struct
    operating_contract: _struct_pb2.Struct
    purpose: str
    lifetime: str
    effort_refs: _containers.RepeatedScalarFieldContainer[str]
    archived: bool
    home_path: str
    def __init__(self, id: _Optional[str] = ..., display_name: _Optional[str] = ..., mission: _Optional[str] = ..., enabled: _Optional[bool] = ..., runtime: _Optional[_Union[_struct_pb2.Struct, _Mapping]] = ..., coordination: _Optional[_Union[_struct_pb2.Struct, _Mapping]] = ..., execution: _Optional[_Union[_struct_pb2.Struct, _Mapping]] = ..., operating_contract: _Optional[_Union[_struct_pb2.Struct, _Mapping]] = ..., purpose: _Optional[str] = ..., lifetime: _Optional[str] = ..., effort_refs: _Optional[_Iterable[str]] = ..., archived: _Optional[bool] = ..., home_path: _Optional[str] = ...) -> None: ...

class ListTeamsRequest(_message.Message):
    __slots__ = ("include_roster",)
    INCLUDE_ROSTER_FIELD_NUMBER: _ClassVar[int]
    include_roster: bool
    def __init__(self, include_roster: _Optional[bool] = ...) -> None: ...

class TeamRoster(_message.Message):
    __slots__ = ("agent_ids",)
    AGENT_IDS_FIELD_NUMBER: _ClassVar[int]
    agent_ids: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, agent_ids: _Optional[_Iterable[str]] = ...) -> None: ...

class ListTeamsResponse(_message.Message):
    __slots__ = ("teams", "rosters")
    class RostersEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: TeamRoster
        def __init__(self, key: _Optional[str] = ..., value: _Optional[_Union[TeamRoster, _Mapping]] = ...) -> None: ...
    TEAMS_FIELD_NUMBER: _ClassVar[int]
    ROSTERS_FIELD_NUMBER: _ClassVar[int]
    teams: _containers.RepeatedCompositeFieldContainer[Team]
    rosters: _containers.MessageMap[str, TeamRoster]
    def __init__(self, teams: _Optional[_Iterable[_Union[Team, _Mapping]]] = ..., rosters: _Optional[_Mapping[str, TeamRoster]] = ...) -> None: ...

class GetTeamRequest(_message.Message):
    __slots__ = ("id",)
    ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    def __init__(self, id: _Optional[str] = ...) -> None: ...

class CreateTeamRequest(_message.Message):
    __slots__ = ("team",)
    TEAM_FIELD_NUMBER: _ClassVar[int]
    team: TeamInput
    def __init__(self, team: _Optional[_Union[TeamInput, _Mapping]] = ...) -> None: ...

class UpdateTeamRequest(_message.Message):
    __slots__ = ("id", "team", "update_mask")
    ID_FIELD_NUMBER: _ClassVar[int]
    TEAM_FIELD_NUMBER: _ClassVar[int]
    UPDATE_MASK_FIELD_NUMBER: _ClassVar[int]
    id: str
    team: TeamInput
    update_mask: _field_mask_pb2.FieldMask
    def __init__(self, id: _Optional[str] = ..., team: _Optional[_Union[TeamInput, _Mapping]] = ..., update_mask: _Optional[_Union[_field_mask_pb2.FieldMask, _Mapping]] = ...) -> None: ...

class DeleteTeamRequest(_message.Message):
    __slots__ = ("id",)
    ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    def __init__(self, id: _Optional[str] = ...) -> None: ...

class DeleteTeamResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ExclusiveMember(_message.Message):
    __slots__ = ("agent_id", "display_name")
    AGENT_ID_FIELD_NUMBER: _ClassVar[int]
    DISPLAY_NAME_FIELD_NUMBER: _ClassVar[int]
    agent_id: str
    display_name: str
    def __init__(self, agent_id: _Optional[str] = ..., display_name: _Optional[str] = ...) -> None: ...

class GetExclusiveMembersRequest(_message.Message):
    __slots__ = ("team_id",)
    TEAM_ID_FIELD_NUMBER: _ClassVar[int]
    team_id: str
    def __init__(self, team_id: _Optional[str] = ...) -> None: ...

class ExclusiveMembersResponse(_message.Message):
    __slots__ = ("team_id", "members")
    TEAM_ID_FIELD_NUMBER: _ClassVar[int]
    MEMBERS_FIELD_NUMBER: _ClassVar[int]
    team_id: str
    members: _containers.RepeatedCompositeFieldContainer[ExclusiveMember]
    def __init__(self, team_id: _Optional[str] = ..., members: _Optional[_Iterable[_Union[ExclusiveMember, _Mapping]]] = ...) -> None: ...

class AddMemberRequest(_message.Message):
    __slots__ = ("team_id", "agent_id", "roles")
    TEAM_ID_FIELD_NUMBER: _ClassVar[int]
    AGENT_ID_FIELD_NUMBER: _ClassVar[int]
    ROLES_FIELD_NUMBER: _ClassVar[int]
    team_id: str
    agent_id: str
    roles: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, team_id: _Optional[str] = ..., agent_id: _Optional[str] = ..., roles: _Optional[_Iterable[str]] = ...) -> None: ...

class UpdateMemberRequest(_message.Message):
    __slots__ = ("team_id", "agent_id", "roles", "status")
    TEAM_ID_FIELD_NUMBER: _ClassVar[int]
    AGENT_ID_FIELD_NUMBER: _ClassVar[int]
    ROLES_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    team_id: str
    agent_id: str
    roles: _containers.RepeatedScalarFieldContainer[str]
    status: str
    def __init__(self, team_id: _Optional[str] = ..., agent_id: _Optional[str] = ..., roles: _Optional[_Iterable[str]] = ..., status: _Optional[str] = ...) -> None: ...

class RemoveMemberRequest(_message.Message):
    __slots__ = ("team_id", "agent_id")
    TEAM_ID_FIELD_NUMBER: _ClassVar[int]
    AGENT_ID_FIELD_NUMBER: _ClassVar[int]
    team_id: str
    agent_id: str
    def __init__(self, team_id: _Optional[str] = ..., agent_id: _Optional[str] = ...) -> None: ...

class RemoveMemberResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class GetRolesRequest(_message.Message):
    __slots__ = ("team_id",)
    TEAM_ID_FIELD_NUMBER: _ClassVar[int]
    team_id: str
    def __init__(self, team_id: _Optional[str] = ...) -> None: ...

class GetRolesResponse(_message.Message):
    __slots__ = ("roles",)
    ROLES_FIELD_NUMBER: _ClassVar[int]
    roles: _containers.RepeatedCompositeFieldContainer[Role]
    def __init__(self, roles: _Optional[_Iterable[_Union[Role, _Mapping]]] = ...) -> None: ...

class SetRolesRequest(_message.Message):
    __slots__ = ("team_id", "roles")
    TEAM_ID_FIELD_NUMBER: _ClassVar[int]
    ROLES_FIELD_NUMBER: _ClassVar[int]
    team_id: str
    roles: _containers.RepeatedCompositeFieldContainer[Role]
    def __init__(self, team_id: _Optional[str] = ..., roles: _Optional[_Iterable[_Union[Role, _Mapping]]] = ...) -> None: ...

class SharedFileEntry(_message.Message):
    __slots__ = ("path", "is_dir", "size")
    PATH_FIELD_NUMBER: _ClassVar[int]
    IS_DIR_FIELD_NUMBER: _ClassVar[int]
    SIZE_FIELD_NUMBER: _ClassVar[int]
    path: str
    is_dir: bool
    size: int
    def __init__(self, path: _Optional[str] = ..., is_dir: _Optional[bool] = ..., size: _Optional[int] = ...) -> None: ...

class ListSharedFilesRequest(_message.Message):
    __slots__ = ("team_id",)
    TEAM_ID_FIELD_NUMBER: _ClassVar[int]
    team_id: str
    def __init__(self, team_id: _Optional[str] = ...) -> None: ...

class ListSharedFilesResponse(_message.Message):
    __slots__ = ("team_id", "files")
    TEAM_ID_FIELD_NUMBER: _ClassVar[int]
    FILES_FIELD_NUMBER: _ClassVar[int]
    team_id: str
    files: _containers.RepeatedCompositeFieldContainer[SharedFileEntry]
    def __init__(self, team_id: _Optional[str] = ..., files: _Optional[_Iterable[_Union[SharedFileEntry, _Mapping]]] = ...) -> None: ...

class SharedFileContent(_message.Message):
    __slots__ = ("team_id", "path", "content", "content_bytes", "content_type", "content_truncated", "preview_data_url")
    TEAM_ID_FIELD_NUMBER: _ClassVar[int]
    PATH_FIELD_NUMBER: _ClassVar[int]
    CONTENT_FIELD_NUMBER: _ClassVar[int]
    CONTENT_BYTES_FIELD_NUMBER: _ClassVar[int]
    CONTENT_TYPE_FIELD_NUMBER: _ClassVar[int]
    CONTENT_TRUNCATED_FIELD_NUMBER: _ClassVar[int]
    PREVIEW_DATA_URL_FIELD_NUMBER: _ClassVar[int]
    team_id: str
    path: str
    content: str
    content_bytes: bytes
    content_type: str
    content_truncated: bool
    preview_data_url: str
    def __init__(self, team_id: _Optional[str] = ..., path: _Optional[str] = ..., content: _Optional[str] = ..., content_bytes: _Optional[bytes] = ..., content_type: _Optional[str] = ..., content_truncated: _Optional[bool] = ..., preview_data_url: _Optional[str] = ...) -> None: ...

class GetSharedFileRequest(_message.Message):
    __slots__ = ("team_id", "path")
    TEAM_ID_FIELD_NUMBER: _ClassVar[int]
    PATH_FIELD_NUMBER: _ClassVar[int]
    team_id: str
    path: str
    def __init__(self, team_id: _Optional[str] = ..., path: _Optional[str] = ...) -> None: ...

class SetSharedFileRequest(_message.Message):
    __slots__ = ("team_id", "path", "content")
    TEAM_ID_FIELD_NUMBER: _ClassVar[int]
    PATH_FIELD_NUMBER: _ClassVar[int]
    CONTENT_FIELD_NUMBER: _ClassVar[int]
    team_id: str
    path: str
    content: str
    def __init__(self, team_id: _Optional[str] = ..., path: _Optional[str] = ..., content: _Optional[str] = ...) -> None: ...

class CreateSharedFileRequest(_message.Message):
    __slots__ = ("team_id", "path", "content", "is_dir")
    TEAM_ID_FIELD_NUMBER: _ClassVar[int]
    PATH_FIELD_NUMBER: _ClassVar[int]
    CONTENT_FIELD_NUMBER: _ClassVar[int]
    IS_DIR_FIELD_NUMBER: _ClassVar[int]
    team_id: str
    path: str
    content: str
    is_dir: bool
    def __init__(self, team_id: _Optional[str] = ..., path: _Optional[str] = ..., content: _Optional[str] = ..., is_dir: _Optional[bool] = ...) -> None: ...

class RenameSharedFileRequest(_message.Message):
    __slots__ = ("team_id", "to")
    TEAM_ID_FIELD_NUMBER: _ClassVar[int]
    FROM_FIELD_NUMBER: _ClassVar[int]
    TO_FIELD_NUMBER: _ClassVar[int]
    team_id: str
    to: str
    def __init__(self, team_id: _Optional[str] = ..., to: _Optional[str] = ..., **kwargs) -> None: ...

class DeleteSharedFileRequest(_message.Message):
    __slots__ = ("team_id", "path")
    TEAM_ID_FIELD_NUMBER: _ClassVar[int]
    PATH_FIELD_NUMBER: _ClassVar[int]
    team_id: str
    path: str
    def __init__(self, team_id: _Optional[str] = ..., path: _Optional[str] = ...) -> None: ...

class DeleteSharedFileResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ListEffortWorkspacesRequest(_message.Message):
    __slots__ = ("team_id",)
    TEAM_ID_FIELD_NUMBER: _ClassVar[int]
    team_id: str
    def __init__(self, team_id: _Optional[str] = ...) -> None: ...

class EffortWorkspaceFile(_message.Message):
    __slots__ = ("path", "is_dir", "size")
    PATH_FIELD_NUMBER: _ClassVar[int]
    IS_DIR_FIELD_NUMBER: _ClassVar[int]
    SIZE_FIELD_NUMBER: _ClassVar[int]
    path: str
    is_dir: bool
    size: int
    def __init__(self, path: _Optional[str] = ..., is_dir: _Optional[bool] = ..., size: _Optional[int] = ...) -> None: ...

class EffortWorkspace(_message.Message):
    __slots__ = ("effort_ref", "slug", "stage", "files")
    EFFORT_REF_FIELD_NUMBER: _ClassVar[int]
    SLUG_FIELD_NUMBER: _ClassVar[int]
    STAGE_FIELD_NUMBER: _ClassVar[int]
    FILES_FIELD_NUMBER: _ClassVar[int]
    effort_ref: str
    slug: str
    stage: str
    files: _containers.RepeatedCompositeFieldContainer[EffortWorkspaceFile]
    def __init__(self, effort_ref: _Optional[str] = ..., slug: _Optional[str] = ..., stage: _Optional[str] = ..., files: _Optional[_Iterable[_Union[EffortWorkspaceFile, _Mapping]]] = ...) -> None: ...

class EffortWorkspaceUnavailable(_message.Message):
    __slots__ = ("effort_ref", "reason")
    EFFORT_REF_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    effort_ref: str
    reason: str
    def __init__(self, effort_ref: _Optional[str] = ..., reason: _Optional[str] = ...) -> None: ...

class EffortWorkspaceListResponse(_message.Message):
    __slots__ = ("team_id", "workspaces", "unavailable")
    TEAM_ID_FIELD_NUMBER: _ClassVar[int]
    WORKSPACES_FIELD_NUMBER: _ClassVar[int]
    UNAVAILABLE_FIELD_NUMBER: _ClassVar[int]
    team_id: str
    workspaces: _containers.RepeatedCompositeFieldContainer[EffortWorkspace]
    unavailable: _containers.RepeatedCompositeFieldContainer[EffortWorkspaceUnavailable]
    def __init__(self, team_id: _Optional[str] = ..., workspaces: _Optional[_Iterable[_Union[EffortWorkspace, _Mapping]]] = ..., unavailable: _Optional[_Iterable[_Union[EffortWorkspaceUnavailable, _Mapping]]] = ...) -> None: ...

class GetEffortWorkspaceContentRequest(_message.Message):
    __slots__ = ("effort_ref", "path")
    EFFORT_REF_FIELD_NUMBER: _ClassVar[int]
    PATH_FIELD_NUMBER: _ClassVar[int]
    effort_ref: str
    path: str
    def __init__(self, effort_ref: _Optional[str] = ..., path: _Optional[str] = ...) -> None: ...

class EffortWorkspaceContent(_message.Message):
    __slots__ = ("effort_ref", "path", "content", "content_bytes", "content_type", "content_truncated", "preview_data_url")
    EFFORT_REF_FIELD_NUMBER: _ClassVar[int]
    PATH_FIELD_NUMBER: _ClassVar[int]
    CONTENT_FIELD_NUMBER: _ClassVar[int]
    CONTENT_BYTES_FIELD_NUMBER: _ClassVar[int]
    CONTENT_TYPE_FIELD_NUMBER: _ClassVar[int]
    CONTENT_TRUNCATED_FIELD_NUMBER: _ClassVar[int]
    PREVIEW_DATA_URL_FIELD_NUMBER: _ClassVar[int]
    effort_ref: str
    path: str
    content: str
    content_bytes: bytes
    content_type: str
    content_truncated: bool
    preview_data_url: str
    def __init__(self, effort_ref: _Optional[str] = ..., path: _Optional[str] = ..., content: _Optional[str] = ..., content_bytes: _Optional[bytes] = ..., content_type: _Optional[str] = ..., content_truncated: _Optional[bool] = ..., preview_data_url: _Optional[str] = ...) -> None: ...

class OrgEdge(_message.Message):
    __slots__ = ("manager_agent_id", "report_agent_id")
    MANAGER_AGENT_ID_FIELD_NUMBER: _ClassVar[int]
    REPORT_AGENT_ID_FIELD_NUMBER: _ClassVar[int]
    manager_agent_id: str
    report_agent_id: str
    def __init__(self, manager_agent_id: _Optional[str] = ..., report_agent_id: _Optional[str] = ...) -> None: ...

class ManagedTeamEdge(_message.Message):
    __slots__ = ("manager_team_id", "managed_team_id", "relationship", "authority_ref", "status")
    MANAGER_TEAM_ID_FIELD_NUMBER: _ClassVar[int]
    MANAGED_TEAM_ID_FIELD_NUMBER: _ClassVar[int]
    RELATIONSHIP_FIELD_NUMBER: _ClassVar[int]
    AUTHORITY_REF_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    manager_team_id: str
    managed_team_id: str
    relationship: str
    authority_ref: str
    status: str
    def __init__(self, manager_team_id: _Optional[str] = ..., managed_team_id: _Optional[str] = ..., relationship: _Optional[str] = ..., authority_ref: _Optional[str] = ..., status: _Optional[str] = ...) -> None: ...

class OrgChart(_message.Message):
    __slots__ = ("team_id", "edges", "managed_team_edges")
    TEAM_ID_FIELD_NUMBER: _ClassVar[int]
    EDGES_FIELD_NUMBER: _ClassVar[int]
    MANAGED_TEAM_EDGES_FIELD_NUMBER: _ClassVar[int]
    team_id: str
    edges: _containers.RepeatedCompositeFieldContainer[OrgEdge]
    managed_team_edges: _containers.RepeatedCompositeFieldContainer[ManagedTeamEdge]
    def __init__(self, team_id: _Optional[str] = ..., edges: _Optional[_Iterable[_Union[OrgEdge, _Mapping]]] = ..., managed_team_edges: _Optional[_Iterable[_Union[ManagedTeamEdge, _Mapping]]] = ...) -> None: ...

class GetOrgChartRequest(_message.Message):
    __slots__ = ("team_id",)
    TEAM_ID_FIELD_NUMBER: _ClassVar[int]
    team_id: str
    def __init__(self, team_id: _Optional[str] = ...) -> None: ...

class SetOrgChartRequest(_message.Message):
    __slots__ = ("team_id", "edges", "managed_team_edges")
    TEAM_ID_FIELD_NUMBER: _ClassVar[int]
    EDGES_FIELD_NUMBER: _ClassVar[int]
    MANAGED_TEAM_EDGES_FIELD_NUMBER: _ClassVar[int]
    team_id: str
    edges: _containers.RepeatedCompositeFieldContainer[OrgEdge]
    managed_team_edges: _containers.RepeatedCompositeFieldContainer[ManagedTeamEdge]
    def __init__(self, team_id: _Optional[str] = ..., edges: _Optional[_Iterable[_Union[OrgEdge, _Mapping]]] = ..., managed_team_edges: _Optional[_Iterable[_Union[ManagedTeamEdge, _Mapping]]] = ...) -> None: ...

class UpdateOrgChartEdgeRequest(_message.Message):
    __slots__ = ("team_id", "report_agent_id", "manager_agent_id")
    TEAM_ID_FIELD_NUMBER: _ClassVar[int]
    REPORT_AGENT_ID_FIELD_NUMBER: _ClassVar[int]
    MANAGER_AGENT_ID_FIELD_NUMBER: _ClassVar[int]
    team_id: str
    report_agent_id: str
    manager_agent_id: str
    def __init__(self, team_id: _Optional[str] = ..., report_agent_id: _Optional[str] = ..., manager_agent_id: _Optional[str] = ...) -> None: ...

class DeleteOrgChartEdgeRequest(_message.Message):
    __slots__ = ("team_id", "report_agent_id")
    TEAM_ID_FIELD_NUMBER: _ClassVar[int]
    REPORT_AGENT_ID_FIELD_NUMBER: _ClassVar[int]
    team_id: str
    report_agent_id: str
    def __init__(self, team_id: _Optional[str] = ..., report_agent_id: _Optional[str] = ...) -> None: ...

class Message(_message.Message):
    __slots__ = ("id", "team_id", "from_agent_id", "to_agent_id", "content", "created_at")
    ID_FIELD_NUMBER: _ClassVar[int]
    TEAM_ID_FIELD_NUMBER: _ClassVar[int]
    FROM_AGENT_ID_FIELD_NUMBER: _ClassVar[int]
    TO_AGENT_ID_FIELD_NUMBER: _ClassVar[int]
    CONTENT_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    id: str
    team_id: str
    from_agent_id: str
    to_agent_id: str
    content: str
    created_at: str
    def __init__(self, id: _Optional[str] = ..., team_id: _Optional[str] = ..., from_agent_id: _Optional[str] = ..., to_agent_id: _Optional[str] = ..., content: _Optional[str] = ..., created_at: _Optional[str] = ...) -> None: ...

class Inbox(_message.Message):
    __slots__ = ("team_id", "agent_id", "messages")
    TEAM_ID_FIELD_NUMBER: _ClassVar[int]
    AGENT_ID_FIELD_NUMBER: _ClassVar[int]
    MESSAGES_FIELD_NUMBER: _ClassVar[int]
    team_id: str
    agent_id: str
    messages: _containers.RepeatedCompositeFieldContainer[Message]
    def __init__(self, team_id: _Optional[str] = ..., agent_id: _Optional[str] = ..., messages: _Optional[_Iterable[_Union[Message, _Mapping]]] = ...) -> None: ...

class ListMessagesRequest(_message.Message):
    __slots__ = ("team_id", "agent_id")
    TEAM_ID_FIELD_NUMBER: _ClassVar[int]
    AGENT_ID_FIELD_NUMBER: _ClassVar[int]
    team_id: str
    agent_id: str
    def __init__(self, team_id: _Optional[str] = ..., agent_id: _Optional[str] = ...) -> None: ...

class SendMessageRequest(_message.Message):
    __slots__ = ("team_id", "agent_id", "from_agent_id", "content")
    TEAM_ID_FIELD_NUMBER: _ClassVar[int]
    AGENT_ID_FIELD_NUMBER: _ClassVar[int]
    FROM_AGENT_ID_FIELD_NUMBER: _ClassVar[int]
    CONTENT_FIELD_NUMBER: _ClassVar[int]
    team_id: str
    agent_id: str
    from_agent_id: str
    content: str
    def __init__(self, team_id: _Optional[str] = ..., agent_id: _Optional[str] = ..., from_agent_id: _Optional[str] = ..., content: _Optional[str] = ...) -> None: ...

class ClearMessagesRequest(_message.Message):
    __slots__ = ("team_id", "agent_id")
    TEAM_ID_FIELD_NUMBER: _ClassVar[int]
    AGENT_ID_FIELD_NUMBER: _ClassVar[int]
    team_id: str
    agent_id: str
    def __init__(self, team_id: _Optional[str] = ..., agent_id: _Optional[str] = ...) -> None: ...

class ClearMessagesResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class DeleteMessageRequest(_message.Message):
    __slots__ = ("team_id", "agent_id", "message_id")
    TEAM_ID_FIELD_NUMBER: _ClassVar[int]
    AGENT_ID_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_ID_FIELD_NUMBER: _ClassVar[int]
    team_id: str
    agent_id: str
    message_id: str
    def __init__(self, team_id: _Optional[str] = ..., agent_id: _Optional[str] = ..., message_id: _Optional[str] = ...) -> None: ...

class DeleteMessageResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class AvailableClaudeCodeTeam(_message.Message):
    __slots__ = ("name", "member_count")
    NAME_FIELD_NUMBER: _ClassVar[int]
    MEMBER_COUNT_FIELD_NUMBER: _ClassVar[int]
    name: str
    member_count: int
    def __init__(self, name: _Optional[str] = ..., member_count: _Optional[int] = ...) -> None: ...

class ListAvailableClaudeCodeTeamsRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ListAvailableClaudeCodeTeamsResponse(_message.Message):
    __slots__ = ("teams",)
    TEAMS_FIELD_NUMBER: _ClassVar[int]
    teams: _containers.RepeatedCompositeFieldContainer[AvailableClaudeCodeTeam]
    def __init__(self, teams: _Optional[_Iterable[_Union[AvailableClaudeCodeTeam, _Mapping]]] = ...) -> None: ...

class ImportClaudeCodeTeamRequest(_message.Message):
    __slots__ = ("team_name",)
    TEAM_NAME_FIELD_NUMBER: _ClassVar[int]
    team_name: str
    def __init__(self, team_name: _Optional[str] = ...) -> None: ...

class ExportClaudeCodeTeamRequest(_message.Message):
    __slots__ = ("team_id",)
    TEAM_ID_FIELD_NUMBER: _ClassVar[int]
    team_id: str
    def __init__(self, team_id: _Optional[str] = ...) -> None: ...

class ExportClaudeCodeTeamResponse(_message.Message):
    __slots__ = ("team_id", "export")
    TEAM_ID_FIELD_NUMBER: _ClassVar[int]
    EXPORT_FIELD_NUMBER: _ClassVar[int]
    team_id: str
    export: _struct_pb2.Struct
    def __init__(self, team_id: _Optional[str] = ..., export: _Optional[_Union[_struct_pb2.Struct, _Mapping]] = ...) -> None: ...

class KnowledgeEntry(_message.Message):
    __slots__ = ("id", "at", "topic", "content", "source", "supersedes", "caller", "caller_note", "attribution", "closure")
    ID_FIELD_NUMBER: _ClassVar[int]
    AT_FIELD_NUMBER: _ClassVar[int]
    TOPIC_FIELD_NUMBER: _ClassVar[int]
    CONTENT_FIELD_NUMBER: _ClassVar[int]
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    SUPERSEDES_FIELD_NUMBER: _ClassVar[int]
    CALLER_FIELD_NUMBER: _ClassVar[int]
    CALLER_NOTE_FIELD_NUMBER: _ClassVar[int]
    ATTRIBUTION_FIELD_NUMBER: _ClassVar[int]
    CLOSURE_FIELD_NUMBER: _ClassVar[int]
    id: str
    at: str
    topic: str
    content: str
    source: str
    supersedes: str
    caller: str
    caller_note: str
    attribution: _struct_pb2.Struct
    closure: KnowledgeClosure
    def __init__(self, id: _Optional[str] = ..., at: _Optional[str] = ..., topic: _Optional[str] = ..., content: _Optional[str] = ..., source: _Optional[str] = ..., supersedes: _Optional[str] = ..., caller: _Optional[str] = ..., caller_note: _Optional[str] = ..., attribution: _Optional[_Union[_struct_pb2.Struct, _Mapping]] = ..., closure: _Optional[_Union[KnowledgeClosure, _Mapping]] = ...) -> None: ...

class KnowledgeClosure(_message.Message):
    __slots__ = ("knowledge_id", "reason", "ref", "note", "actor", "at")
    KNOWLEDGE_ID_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    REF_FIELD_NUMBER: _ClassVar[int]
    NOTE_FIELD_NUMBER: _ClassVar[int]
    ACTOR_FIELD_NUMBER: _ClassVar[int]
    AT_FIELD_NUMBER: _ClassVar[int]
    knowledge_id: str
    reason: str
    ref: str
    note: str
    actor: str
    at: str
    def __init__(self, knowledge_id: _Optional[str] = ..., reason: _Optional[str] = ..., ref: _Optional[str] = ..., note: _Optional[str] = ..., actor: _Optional[str] = ..., at: _Optional[str] = ...) -> None: ...

class ListKnowledgeRequest(_message.Message):
    __slots__ = ("team_id", "topic", "topic_prefix", "last", "include_closed")
    TEAM_ID_FIELD_NUMBER: _ClassVar[int]
    TOPIC_FIELD_NUMBER: _ClassVar[int]
    TOPIC_PREFIX_FIELD_NUMBER: _ClassVar[int]
    LAST_FIELD_NUMBER: _ClassVar[int]
    INCLUDE_CLOSED_FIELD_NUMBER: _ClassVar[int]
    team_id: str
    topic: str
    topic_prefix: str
    last: int
    include_closed: bool
    def __init__(self, team_id: _Optional[str] = ..., topic: _Optional[str] = ..., topic_prefix: _Optional[str] = ..., last: _Optional[int] = ..., include_closed: _Optional[bool] = ...) -> None: ...

class ListKnowledgeResponse(_message.Message):
    __slots__ = ("team_id", "entries", "total")
    TEAM_ID_FIELD_NUMBER: _ClassVar[int]
    ENTRIES_FIELD_NUMBER: _ClassVar[int]
    TOTAL_FIELD_NUMBER: _ClassVar[int]
    team_id: str
    entries: _containers.RepeatedCompositeFieldContainer[KnowledgeEntry]
    total: int
    def __init__(self, team_id: _Optional[str] = ..., entries: _Optional[_Iterable[_Union[KnowledgeEntry, _Mapping]]] = ..., total: _Optional[int] = ...) -> None: ...

class CloseKnowledgeRequest(_message.Message):
    __slots__ = ("team_id", "knowledge_id", "reason", "ref", "note")
    TEAM_ID_FIELD_NUMBER: _ClassVar[int]
    KNOWLEDGE_ID_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    REF_FIELD_NUMBER: _ClassVar[int]
    NOTE_FIELD_NUMBER: _ClassVar[int]
    team_id: str
    knowledge_id: str
    reason: str
    ref: str
    note: str
    def __init__(self, team_id: _Optional[str] = ..., knowledge_id: _Optional[str] = ..., reason: _Optional[str] = ..., ref: _Optional[str] = ..., note: _Optional[str] = ...) -> None: ...

class AddKnowledgeRequest(_message.Message):
    __slots__ = ("team_id", "topic", "content", "caller_note", "source", "supersedes")
    TEAM_ID_FIELD_NUMBER: _ClassVar[int]
    TOPIC_FIELD_NUMBER: _ClassVar[int]
    CONTENT_FIELD_NUMBER: _ClassVar[int]
    CALLER_NOTE_FIELD_NUMBER: _ClassVar[int]
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    SUPERSEDES_FIELD_NUMBER: _ClassVar[int]
    team_id: str
    topic: str
    content: str
    caller_note: str
    source: str
    supersedes: str
    def __init__(self, team_id: _Optional[str] = ..., topic: _Optional[str] = ..., content: _Optional[str] = ..., caller_note: _Optional[str] = ..., source: _Optional[str] = ..., supersedes: _Optional[str] = ...) -> None: ...

class UpdateKnowledgeRequest(_message.Message):
    __slots__ = ("team_id", "knowledge_id", "topic", "content", "source", "supersedes", "update_mask")
    TEAM_ID_FIELD_NUMBER: _ClassVar[int]
    KNOWLEDGE_ID_FIELD_NUMBER: _ClassVar[int]
    TOPIC_FIELD_NUMBER: _ClassVar[int]
    CONTENT_FIELD_NUMBER: _ClassVar[int]
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    SUPERSEDES_FIELD_NUMBER: _ClassVar[int]
    UPDATE_MASK_FIELD_NUMBER: _ClassVar[int]
    team_id: str
    knowledge_id: str
    topic: str
    content: str
    source: str
    supersedes: str
    update_mask: _field_mask_pb2.FieldMask
    def __init__(self, team_id: _Optional[str] = ..., knowledge_id: _Optional[str] = ..., topic: _Optional[str] = ..., content: _Optional[str] = ..., source: _Optional[str] = ..., supersedes: _Optional[str] = ..., update_mask: _Optional[_Union[_field_mask_pb2.FieldMask, _Mapping]] = ...) -> None: ...

class DeleteKnowledgeRequest(_message.Message):
    __slots__ = ("team_id", "knowledge_id")
    TEAM_ID_FIELD_NUMBER: _ClassVar[int]
    KNOWLEDGE_ID_FIELD_NUMBER: _ClassVar[int]
    team_id: str
    knowledge_id: str
    def __init__(self, team_id: _Optional[str] = ..., knowledge_id: _Optional[str] = ...) -> None: ...

class DeleteKnowledgeResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...
