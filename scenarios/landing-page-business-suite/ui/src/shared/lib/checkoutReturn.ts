import { useEffect, useState } from 'react';
import { apiPost } from '../api/common';

/**
 * Stripe sends a buyer back with their checkout's ID. Telling the server makes
 * it ask Stripe now instead of waiting for Stripe's notice. A failure changes
 * nothing the page says: the server keeps looking by itself.
 */
export function useCheckoutReturn(sessionId: string | null) {
  const [looked, setLooked] = useState(false);
  useEffect(() => {
    if (!sessionId?.startsWith('cs_')) return;
    void apiPost('/checkout/confirm', { session_id: sessionId })
      .then(() => { setLooked(true); })
      .catch(() => undefined);
  }, [sessionId]);
  return looked;
}
