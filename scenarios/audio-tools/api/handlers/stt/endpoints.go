package stt

import "audio-tools/internal/modulekit"

var Endpoints = []modulekit.EndpointDescriptor{
	{ID: "stt.submit_recording_job", Path: "/vrooli.audio_tools.v1.stt.RecordingJobsService/SubmitRecordingJob", Method: "POST", Category: "stt"},
	{ID: "stt.get_recording_job", Path: "/vrooli.audio_tools.v1.stt.RecordingJobsService/GetRecordingJob", Method: "POST", Category: "stt"},
	{ID: "stt.list_recording_jobs", Path: "/vrooli.audio_tools.v1.stt.RecordingJobsService/ListRecordingJobs", Method: "POST", Category: "stt"},
	{ID: "stt.cancel_recording_job", Path: "/vrooli.audio_tools.v1.stt.RecordingJobsService/CancelRecordingJob", Method: "POST", Category: "stt"},
	{ID: "stt.retry_recording_job", Path: "/vrooli.audio_tools.v1.stt.RecordingJobsService/RetryRecordingJob", Method: "POST", Category: "stt"},
	{
		ID: "stt.transcribe", Path: "/vrooli.audio_tools.v1.stt.STTService/Transcribe",
		Method: "POST", Summary: "Transcribe audio via STT provider chain (Connect-RPC)",
		Category: "stt",
	},
	{
		ID: "stt.transcribe_stream", Path: "/vrooli.audio_tools.v1.stt.STTService/TranscribeStream",
		Method: "POST", Summary: "Proto-owned bidirectional speech transcription for transports with client-streaming support",
		Category: "stt",
	},
	{
		ID: "stt.transcribe_stream_browser", Path: BrowserTranscribeStreamWebSocketPath,
		Method: "GET", Summary: "Browser WebSocket wire adapter for the TranscribeStream protobuf v2 contract",
		Category: "stt",
		RESTException: &modulekit.RESTException{
			Reason: modulekit.RESTReasonStreamUpgrade,
			Note:   "The browser WebSocket upgrade carries the existing TranscribeStream protobuf v2 request and event envelopes because Connect-Web does not support client-streaming request bodies.",
			ProtoPayloads: &modulekit.RESTProtoPayloads{
				Request:  modulekit.RESTPayload{ProtoFullName: "vrooli.audio_tools.v1.stt.TranscribeStreamRequest", Transport: "websocket_binary", Conformance: "proto_binary"},
				Response: modulekit.RESTPayload{ProtoFullName: "vrooli.audio_tools.v1.stt.TranscribeStreamEvent", Transport: "websocket_binary", Conformance: "proto_binary"},
				Error:    modulekit.RESTPayload{ProtoFullName: "vrooli.audio_tools.v1.stt.TranscribeStreamEvent", Transport: "websocket_binary", Conformance: "proto_binary"},
			},
		},
	},
	{ID: "stt.get_supported_formats", Path: "/vrooli.audio_tools.v1.stt.STTService/GetSupportedFormats", Method: "POST", Summary: "Report the STT ingress audio-format capability matrix", Category: "stt"},
	{ID: "stt.list_engines", Path: "/vrooli.audio_tools.v1.stt.STTService/ListEngines", Method: "POST", Summary: "List selectable STT engines (manifest-derived) with availability", Category: "stt"},
	{ID: "stt.get_route_evidence", Path: "/vrooli.audio_tools.v1.stt.STTService/GetRouteEvidence", Method: "POST", Summary: "Preview automatic dictation eligibility", Category: "stt"},
	{ID: "stt.get_stream_config", Path: "/vrooli.audio_tools.v1.stt.STTAdminService/GetStreamConfig", Method: "POST", Category: "stt"},
	{ID: "stt.update_stream_config", Path: "/vrooli.audio_tools.v1.stt.STTAdminService/UpdateStreamConfig", Method: "POST", Category: "stt"},
	{ID: "stt.get_engine_switch_impact", Path: "/vrooli.audio_tools.v1.stt.STTAdminService/GetEngineSwitchImpact", Method: "POST", Summary: "Report shared-resource impact of switching the active engine", Category: "stt"},
	{ID: "stt.get_wakeword_config", Path: "/vrooli.audio_tools.v1.stt.STTAdminService/GetWakeWordConfig", Method: "POST", Category: "stt"},
	{ID: "stt.update_wakeword_template", Path: "/vrooli.audio_tools.v1.stt.STTAdminService/UpdateWakeWordTemplate", Method: "POST", Category: "stt"},
	{ID: "stt.delete_wakeword_template", Path: "/vrooli.audio_tools.v1.stt.STTAdminService/DeleteWakeWordTemplate", Method: "POST", Category: "stt"},
	{ID: "stt.get_speaker_config", Path: "/vrooli.audio_tools.v1.stt.STTAdminService/GetSpeakerConfig", Method: "POST", Category: "stt"},
	{ID: "stt.update_speaker_config", Path: "/vrooli.audio_tools.v1.stt.STTAdminService/UpdateSpeakerConfig", Method: "POST", Category: "stt"},
	{ID: "stt.get_speaker_status", Path: "/vrooli.audio_tools.v1.stt.STTAdminService/GetSpeakerStatus", Method: "POST", Category: "stt"},
	{ID: "stt.list_speaker_profiles", Path: "/vrooli.audio_tools.v1.stt.STTAdminService/ListSpeakerProfiles", Method: "POST", Category: "stt"},
	{ID: "stt.enroll_speaker_profile", Path: "/vrooli.audio_tools.v1.stt.STTAdminService/EnrollSpeakerProfile", Method: "POST", Category: "stt"},
	{ID: "stt.clear_speaker_profile_binding", Path: "/vrooli.audio_tools.v1.stt.STTAdminService/ClearSpeakerProfileBinding", Method: "POST", Category: "stt"},
	{ID: "stt.unbind_speaker_profile", Path: "/vrooli.audio_tools.v1.stt.STTAdminService/UnbindSpeakerProfile", Method: "POST", Category: "stt"},
	{ID: "stt.delete_speaker_profile", Path: "/vrooli.audio_tools.v1.stt.STTAdminService/DeleteSpeakerProfile", Method: "POST", Category: "stt"},
	{ID: "stt.list_speaker_profile_clips", Path: "/vrooli.audio_tools.v1.stt.STTAdminService/ListSpeakerProfileClips", Method: "POST", Category: "stt"},
	{ID: "stt.delete_speaker_profile_clip", Path: "/vrooli.audio_tools.v1.stt.STTAdminService/DeleteSpeakerProfileClip", Method: "POST", Category: "stt"},
}
