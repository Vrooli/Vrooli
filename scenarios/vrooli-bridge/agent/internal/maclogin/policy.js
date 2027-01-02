// Fixed, read-only Open Directory query for this process's own account.
// No Apple events, user interaction, caller parameters or credentials.
// Read just the local service account's direct Remote Management setting.
// An empty attribute, an unreadable one and a numeric mask are distinct.
function localSharing(record) {
  try {
    const err = Ref();
    const values = record.valuesForAttributeError("dsAttrTypeNative:naprivs", err);
    if (err[0]) {
      return err[0].code === $.kODErrorRecordAttributeNotFound ? "absent" : "unknown";
    }
    if (!ObjC.unwrap(values) || values.count === 0) return "absent";
    if (values.count !== 1) return "unknown";
    const value = ObjC.unwrap(values.firstObject);
    return /^-?[0-9]{1,10}$/.test(String(value)) ? String(value) : "unknown";
  } catch (_) {
    return "unknown";
  }
}

function run(args) {
  let unavailable = "framework";
  try {
    ObjC.import("Foundation");
    ObjC.import("OpenDirectory");

    unavailable = "directory";
    const node = $.ODNode.nodeWithSessionNameError($.ODSession.defaultSession, "/Search", null);
    if (!ObjC.unwrap(node)) return unavailable;

    unavailable = "record";
    const record = node.recordWithRecordTypeNameAttributesError(
      "dsRecTypeStandard:Users", $.NSUserName(), ["dsAttrTypeStandard:RecordName"], null
    );
    if (!ObjC.unwrap(record)) return unavailable;

    unavailable = "decision";
    const error = Ref();
    if (record.authenticationAllowedAndReturnError(error)) {
      return args[0] === "management" ? "allowed/" + localSharing(record) : "allowed";
    }
    if (!error[0]) return unavailable;
    const code = error[0].code;
    if (typeof code !== "number") return unavailable;
    switch (code) {
      case $.kODErrorCredentialsAccountTemporarilyLocked:
        return "locked";
      case $.kODErrorCredentialsPasswordExpired:
      case $.kODErrorCredentialsPasswordChangeRequired:
        return "change";
      case $.kODErrorCredentialsAccountLocked:
      case $.kODErrorCredentialsAccountDisabled:
      case $.kODErrorCredentialsAccountInactive:
      case $.kODErrorCredentialsAccountExpired:
      case $.kODErrorCredentialsInvalidLogonHours:
        return "denied";
      default:
        return unavailable;
    }
  } catch (_) {
    return unavailable;
  }
}
