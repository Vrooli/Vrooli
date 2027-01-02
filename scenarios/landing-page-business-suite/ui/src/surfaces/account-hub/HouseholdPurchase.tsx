import { useState } from 'react';
import { Link } from 'react-router-dom';
import { getHouseholdLicense } from '../../shared/api/account';

type Props = { app: string; name: string; status: string };

export function HouseholdPurchase({ app, name, status }: Props) {
  const [downloaded, setDownloaded] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState(false);
  const [refunded, setRefunded] = useState(status === 'refunded');
  async function download() {
    setBusy(true);
    setDownloaded(false);
    setError(false);
    try {
      const receipt = await getHouseholdLicense(app);
      setRefunded(receipt.status === 'refunded');
      const file = new Blob([receipt.token], { type: 'application/octet-stream' });
      const url = URL.createObjectURL(file);
      const link = document.createElement('a');
      link.href = url;
      link.download = `${app.replace(/[^a-zA-Z0-9_-]/g, '-')}.vrooli-license`;
      link.click();
      setDownloaded(true);
      window.setTimeout(() => { URL.revokeObjectURL(url); }, 1000);
    } catch {
      setError(true);
    } finally {
      setBusy(false);
    }
  }

  return <section className="account-card account-card-big" aria-label={name}>
    <h2>{name}</h2>
    <p className="account-value">{refunded ? 'Refunded' : 'Household license'}</p>
    <p className="account-fine">{refunded
      ? 'Import the refund record on each computer to remove the purchased features.'
      : 'Save the file to use this purchase offline or move it to another household computer. Your purchase includes a year of updates.'}</p>
    <div className="account-actions">
      <button className="button button-primary" type="button" disabled={busy} onClick={() => { void download(); }}>
        {busy ? 'Preparing file…' : refunded ? 'Save refund record' : 'Save license'}
      </button>
      {!refunded && <Link className="button button-secondary" to="/contact?topic=refund">Request a refund</Link>}
    </div>
    {downloaded && <p role="status">Return to the app and choose the file from Downloads. Keep a copy for the other computers at home.</p>}
    {error && <p role="alert">We couldn’t prepare the file. Try again or contact support.</p>}
  </section>;
}
