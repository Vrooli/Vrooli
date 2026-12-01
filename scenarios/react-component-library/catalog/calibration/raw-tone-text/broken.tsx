export function RawToneTextCalibration({ message }: { message: string }) {
  return (
    <p data-testid="calibration.raw-tone-text" style={{ color: "var(--color-danger)" }}>
      {message}
    </p>
  );
}
