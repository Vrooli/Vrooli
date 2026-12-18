package androidadb

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

func tvInspectionRunner(responses map[string][]byte, errors map[string]error) *scriptedRunner {
	return &scriptedRunner{responses: responses, errors: errors}
}

func TestInspectTVHardwareReportsExplicitFactsWithSources(t *testing.T) {
	runner := tvInspectionRunner(map[string][]byte{
		"adb -s tv shell getprop ro.product.brand":             []byte("Hisense\n"),
		"adb -s tv shell getprop ro.product.model":             []byte("65U8K\n"),
		"adb -s tv shell getprop ro.product.device":            []byte("hisense_tv\n"),
		"adb -s tv shell getprop ro.build.version.release":     []byte("11\n"),
		"adb -s tv shell getprop ro.build.display.id":          []byte("RTM6.2205\n"),
		"adb -s tv shell getprop ro.build.version.incremental": []byte("20260512\n"),
		"adb -s tv shell dumpsys tv_input":                     []byte("TvInputInfo {mId=com.vendor/.InputService/HDMI1, mLabel=HDMI 1, mState=connected}\nTvInputInfo {mId=com.vendor/.InputService/HDMI2, mLabel=HDMI 2, mState=disconnected}\n"),
		"adb -s tv shell dumpsys hdmi_control":                 []byte("mCecEnabled: true\nmCurrentInputId: com.vendor/.InputService/HDMI2\nmActiveSource: physicalAddress=0x2000 portId=2\n"),
		"adb -s tv shell service list":                         []byte("0 hdmi_control: [android.hardware.hdmi.IHdmiControlService/default]\n1 vendor.hisense.tv: [vendor.hisense.tv.IService/default]\n"),
	}, nil)
	report, err := NewWithRunner(runner, "tv").InspectTVHardware(context.Background())
	require.NoError(t, err)
	require.Equal(t, strategy.HardwareFactObserved, report.Brand.Status)
	require.Equal(t, "Hisense", report.Brand.Value)
	require.Equal(t, "adb shell getprop ro.product.brand", report.Brand.EvidenceSource)
	require.Equal(t, "65U8K", report.Model.Value)
	require.Equal(t, strategy.HardwareFactObserved, report.Firmware.Status)
	require.Contains(t, report.Firmware.Value, "display_id=RTM6.2205")
	require.Contains(t, report.Firmware.Value, "incremental=20260512")
	require.Equal(t, strategy.HardwareFactObserved, report.InputEnumeration.Status)
	require.Len(t, report.Inputs, 2)
	require.Equal(t, "com.vendor/.InputService/HDMI1", report.Inputs[0].ID)
	require.Equal(t, "HDMI 1", report.Inputs[0].Name)
	require.Equal(t, 1, *report.Inputs[0].Port)
	require.Equal(t, strategy.HardwareFactObserved, report.Inputs[0].State.Status)
	require.Equal(t, "connected", report.Inputs[0].State.Value)
	require.Equal(t, "adb shell dumpsys tv_input", report.Inputs[0].EvidenceSource)
	require.Equal(t, strategy.HardwareFactObserved, report.CurrentInput.Status)
	require.Contains(t, report.CurrentInput.Value, "HDMI2")
	require.Equal(t, "adb shell dumpsys hdmi_control", report.CurrentInput.EvidenceSource)
	require.Equal(t, strategy.HardwareFactObserved, report.ActiveSource.Status)
	require.Contains(t, report.ActiveSource.Value, "portId=2")
	require.Equal(t, strategy.HardwareFactObserved, report.CEC.Status)
	require.Equal(t, "true", report.CEC.Value)
	require.Equal(t, strategy.HardwareFactObserved, report.VendorServices.Status)
	require.Contains(t, report.VendorServices.Value, "vendor.hisense.tv")
	require.Len(t, report.CapturePaths, 2)
	for _, path := range report.CapturePaths {
		require.Equal(t, strategy.HardwareFactUnknown, path.Status, "inventory must not infer pixel capture support")
	}
	require.Len(t, runner.calls, 9)
}

func TestInspectTVHardwareDoesNotInferCECOrHDMICaptureFromModel(t *testing.T) {
	runner := tvInspectionRunner(map[string][]byte{
		"adb -s tv shell getprop ro.product.brand": []byte("Hisense"),
		"adb -s tv shell getprop ro.product.model": []byte("65U8K"),
		"adb -s tv shell dumpsys tv_input":         []byte("service responded without recognizable input records"),
		"adb -s tv shell dumpsys hdmi_control":     []byte("Device type: TV\nPower status: ON\n"),
		"adb -s tv shell service list":             []byte("0 activity: [android.app.IActivityManager]\n"),
	}, nil)
	report, err := NewWithRunner(runner, "tv").InspectTVHardware(context.Background())
	require.NoError(t, err)
	require.Equal(t, strategy.HardwareFactObserved, report.Model.Status)
	require.Equal(t, strategy.HardwareFactUnknown, report.CEC.Status)
	require.Equal(t, strategy.HardwareFactUnknown, report.CurrentInput.Status)
	require.Equal(t, strategy.HardwareFactUnknown, report.ActiveSource.Status)
	require.Equal(t, strategy.HardwareFactUnknown, report.InputEnumeration.Status)
	require.Empty(t, report.Inputs)
	require.Equal(t, strategy.HardwareFactUnsupported, report.VendorServices.Status)
	require.Contains(t, report.VendorServices.Reason, "does not rule out non-binder")
	for _, path := range report.CapturePaths {
		require.Equal(t, strategy.HardwareFactUnknown, path.Status)
	}
}

func TestInspectTVHardwareOnlyUsesUnsupportedForExplicitMissingServices(t *testing.T) {
	runner := tvInspectionRunner(map[string][]byte{
		"adb -s tv shell getprop ro.product.model": []byte("Hisense"),
		"adb -s tv shell dumpsys tv_input":         []byte("Can't find service: tv_input"),
		"adb -s tv shell dumpsys hdmi_control":     []byte("Can't find service: hdmi_control"),
		"adb -s tv shell service list":             []byte("no vendor-specific binder service"),
	}, nil)
	report, err := NewWithRunner(runner, "tv").InspectTVHardware(context.Background())
	require.NoError(t, err)
	require.Equal(t, strategy.HardwareFactUnsupported, report.InputEnumeration.Status)
	require.Equal(t, strategy.HardwareFactUnsupported, report.CEC.Status)
	require.Equal(t, strategy.HardwareFactUnknown, report.CurrentInput.Status)
	require.Equal(t, strategy.HardwareFactUnsupported, report.VendorServices.Status)
}

func TestInspectTVHardwareDoesNotReportDuplicateOnlyInventoryAsUnique(t *testing.T) {
	const inputID = "com.vendor/.TvInput/HDMI2"
	runner := tvInspectionRunner(map[string][]byte{
		"adb -s tv shell dumpsys tv_input": []byte(
			"TvInputInfo {mId=" + inputID + ", mLabel=HDMI 2, mState=connected}\n" +
				"TvInputInfo {mId=" + inputID + ", mLabel=HDMI 2, mState=disconnected}",
		),
	}, nil)
	report, err := NewWithRunner(runner, "tv").InspectTVHardware(context.Background())
	require.NoError(t, err)
	require.Len(t, report.Inputs, 1)
	require.Equal(t, strategy.HardwareFactUnknown, report.Inputs[0].Status)
	require.Equal(t, strategy.HardwareFactUnknown, report.InputEnumeration.Status)
	require.Contains(t, report.InputEnumeration.Reason, "no unique recognized input identity")
}

func TestInspectTVHardwareFailedReadsRemainUnknown(t *testing.T) {
	runner := tvInspectionRunner(nil, map[string]error{
		"adb -s tv shell getprop ro.product.model": context.DeadlineExceeded,
		"adb -s tv shell dumpsys tv_input":         context.DeadlineExceeded,
		"adb -s tv shell dumpsys hdmi_control":     context.DeadlineExceeded,
		"adb -s tv shell service list":             context.DeadlineExceeded,
	})
	report, err := NewWithRunner(runner, "tv").InspectTVHardware(context.Background())
	require.NoError(t, err, "a report of unknowns is more useful than guessing or failing the whole snapshot")
	require.Equal(t, strategy.HardwareFactUnknown, report.Model.Status)
	require.Equal(t, strategy.HardwareFactUnknown, report.InputEnumeration.Status)
	require.Equal(t, strategy.HardwareFactUnknown, report.CEC.Status)
	require.Equal(t, strategy.HardwareFactUnknown, report.VendorServices.Status)
	require.NotEmpty(t, report.Model.EvidenceSource)
	require.NotEmpty(t, report.Model.Reason)
}

func TestTVHardwareParsersKeepUnknownAndUnsupportedSeparate(t *testing.T) {
	inputs := ParseTVHardwareInputs("mId=com.vendor/.InputService/HDMI3\nmLabel=HDMI 3", "fixture:tv_input")
	require.Len(t, inputs, 1)
	require.Equal(t, strategy.HardwareFactObserved, inputs[0].Status)
	require.Equal(t, 3, *inputs[0].Port)
	require.Empty(t, ParseTVHardwareInputs("input service returned opaque text", "fixture:tv_input"))
	unreportedState := ParseTVHardwareInputs("mId=com.vendor/InputService/HDMI4\nmLabel=HDMI 4", "fixture:tv_input")
	require.Equal(t, strategy.HardwareFactUnknown, unreportedState[0].State.Status)

	cec := ParseCECSignal("mCecEnabled: false", "fixture:hdmi_control")
	require.Equal(t, strategy.HardwareFactObserved, cec.Status)
	require.Equal(t, "false", cec.Value)
	require.Equal(t, strategy.HardwareFactUnsupported, ParseCECSignal("Can't find service: hdmi_control", "fixture:hdmi_control").Status)
	require.Equal(t, strategy.HardwareFactUnknown, ParseCECSignal("service dump with no explicit CEC fields", "fixture:hdmi_control").Status)
	require.Equal(t, strategy.HardwareFactUnknown, ParseCurrentTVInput("mActiveSource: portId=2", "fixture:hdmi_control").Status)
	require.Equal(t, strategy.HardwareFactObserved, ParseActiveTVSource("mActiveSource: portId=2", "fixture:hdmi_control").Status)
}

func TestParseTVHardwareInputsMarksDuplicateExactIDsAmbiguous(t *testing.T) {
	const inputID = "com.vendor/.TvInput/HDMI2"
	inputs := ParseTVHardwareInputs(
		"TvInputInfo {mId="+inputID+", mLabel=HDMI 2, mState=connected}\n"+
			"TvInputInfo {mId="+inputID+", mLabel=HDMI 2, mState=disconnected}",
		"fixture:tv_input",
	)
	require.Len(t, inputs, 1)
	require.Equal(t, inputID, inputs[0].ID)
	require.Equal(t, strategy.HardwareFactUnknown, inputs[0].Status)
	require.Equal(t, strategy.HardwareFactUnknown, inputs[0].State.Status)
	require.Contains(t, inputs[0].State.Reason, "duplicate exact input IDs")
	require.Nil(t, inputs[0].Port, "an ambiguous raw row must not retain a selected HDMI port")
}
