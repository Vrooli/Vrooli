import { useState, type FormEvent } from "react";
import type { Profile } from "@vrooli/proto-types/nutrition-planner/v1/profile/profile_pb";
import { saveKitchenDevices } from "../../api/profile";
import { strings } from "../../consts/strings";
import { getCurrentLocale, useTranslation } from "../../i18n";

type KitchenKey = (typeof strings.kitchen)[keyof typeof strings.kitchen];

const deviceTypeLabels: Record<string, KitchenKey | undefined> = {
  range: strings.kitchen.range, multicooker: strings.kitchen.multicooker, microwave: strings.kitchen.microwave, other: strings.kitchen.otherDevice,
};
const deviceCapabilities: Record<string, Array<{ id: string; label: KitchenKey }> | undefined> = {
  range: [{ id: "cooktop", label: strings.kitchen.cooktop }, { id: "oven", label: strings.kitchen.oven }],
  multicooker: [{ id: "pressure_cook", label: strings.kitchen.pressureCook }, { id: "slow_cook", label: strings.kitchen.slowCook }, { id: "saute", label: strings.kitchen.saute }, { id: "rice_cook", label: strings.kitchen.riceCook }],
  microwave: [{ id: "microwave_heat", label: strings.kitchen.microwaveHeat }],
  other: [{ id: "custom", label: strings.kitchen.customFunction }],
};

export function KitchenDevices({ profile, disabled, pending: savingDevices, setPending: setSavingDevices, onSaved, setError }: {
  profile?: Profile;
  disabled: boolean;
  pending: boolean;
  setPending: (pending: boolean) => void;
  onSaved: (profile: Profile) => void;
  setError: (error: string) => void;
}) {
  const { t } = useTranslation();
  const formatList = new Intl.ListFormat(getCurrentLocale(), { type: "unit" });
  const [deviceID, setDeviceID] = useState("");
  const [deviceType, setDeviceType] = useState("range");
  const [deviceCount, setDeviceCount] = useState("1");
  const [deviceCapacity, setDeviceCapacity] = useState("");
  const [deviceFunctions, setDeviceFunctions] = useState<string[]>([]);

  function clearDeviceDraft() {
    setDeviceID(""); setDeviceType("range"); setDeviceCount("1"); setDeviceCapacity(""); setDeviceFunctions([]);
  }

  async function saveDevice(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!profile || savingDevices || disabled) return;
    setSavingDevices(true); setError("");
    const id = deviceID || `device-${crypto.randomUUID()}`;
    const devices = [...profile.kitchenDevices.filter((device) => device.id !== deviceID), { id, type: deviceType, count: Number(deviceCount), capacity: deviceCapacity.trim(), capabilities: deviceFunctions }];
    try {
      const result = await saveKitchenDevices(profile.workspaceId, devices);
      onSaved(result);
      clearDeviceDraft();
    } catch (reason: unknown) {
      setError(reason instanceof Error ? reason.message : t(strings.kitchen.deviceSaveError));
    } finally { setSavingDevices(false); }
  }

  async function removeDevice(id: string) {
    if (!profile || savingDevices || disabled) return;
    setSavingDevices(true); setError("");
    try {
      const result = await saveKitchenDevices(profile.workspaceId, profile.kitchenDevices.filter((device) => device.id !== id));
      onSaved(result);
      if (deviceID === id) clearDeviceDraft();
    } catch (reason: unknown) {
      setError(reason instanceof Error ? reason.message : t(strings.kitchen.deviceRemoveError));
    } finally { setSavingDevices(false); }
  }

  function editDevice(device: Profile["kitchenDevices"][number]) {
    setDeviceID(device.id); setDeviceType(device.type); setDeviceCount(String(device.count));
    setDeviceCapacity(device.capacity); setDeviceFunctions([...device.capabilities]);
  }

  return <details className="kitchen-device-details">
      <summary>{t(strings.kitchen.devices)}</summary>
      <p className="kitchen-section-note">{t(strings.kitchen.deviceHelp)}</p>
      {profile?.kitchenDevices.length ? <ul className="kitchen-device-list">{profile.kitchenDevices.map((device) => {
        const type = deviceTypeLabels[device.type];
        const functions = device.capabilities.map((id) => {
          const capability = deviceCapabilities[device.type]?.find((option) => option.id === id);
          return capability ? t(capability.label) : id;
        });
        return <li key={device.id}>
          <div><strong>{type ? t(type) : device.type}</strong>
            <span>{t(strings.kitchen.identity, { id: device.id })}</span>
            <span>{t(strings.kitchen.deviceDetails, { count: device.count, capacity: device.capacity })}</span>
            <span>{t(strings.kitchen.deviceFunctions, { functions: functions.length ? formatList.format(functions) : t(strings.kitchen.noFunctions) })}</span>
          </div>
          <div>
            <button type="button" disabled={savingDevices || disabled} onClick={() => editDevice(device)}>{t(strings.kitchen.editDevice)}</button>
            <button type="button" disabled={savingDevices || disabled} onClick={() => void removeDevice(device.id)}>{t(strings.kitchen.removeDevice)}</button>
          </div>
        </li>;
      })}</ul> : <p className="kitchen-empty-copy">{t(strings.kitchen.noDevices)}</p>}
      {profile ? <form className="kitchen-device-form" aria-label={t(deviceID ? strings.kitchen.editDeviceForm : strings.kitchen.addDeviceForm)} onSubmit={(event) => void saveDevice(event)}>
        <label>{t(strings.kitchen.deviceType)}<select value={deviceType} onChange={(event) => { setDeviceType(event.target.value); setDeviceFunctions([]); }}>{Object.entries(deviceTypeLabels).map(([id, label]) => <option key={id} value={id}>{label ? t(label) : id}</option>)}</select></label>
        <label>{t(strings.kitchen.count)}<input type="number" min="1" required value={deviceCount} onChange={(event) => setDeviceCount(event.target.value)} /></label>
        <label>{t(strings.kitchen.capacity)}<input required value={deviceCapacity} onChange={(event) => setDeviceCapacity(event.target.value)} placeholder={t(strings.kitchen.capacityExample)} /></label>
        <fieldset><legend>{t(strings.kitchen.enabledFunctions)}</legend>{deviceCapabilities[deviceType]?.map((capability) => <label key={capability.id}><input type="checkbox" checked={deviceFunctions.includes(capability.id)} onChange={(event) => setDeviceFunctions((current) => event.target.checked ? [...current, capability.id] : current.filter((value) => value !== capability.id))} />{t(capability.label)}</label>)}</fieldset>
        <button type="submit" disabled={savingDevices || disabled}>{t(savingDevices ? strings.kitchen.saving : deviceID ? strings.kitchen.saveDevice : strings.kitchen.addDevice)}</button>
        {deviceID && <button type="button" onClick={clearDeviceDraft}>{t(strings.kitchen.cancelEdit)}</button>}
      </form> : <p className="kitchen-section-note">{t(strings.kitchen.deviceSetup)}</p>}
      <p className="kitchen-note">{t(strings.kitchen.deviceNote)}</p>
    </details>;
}
