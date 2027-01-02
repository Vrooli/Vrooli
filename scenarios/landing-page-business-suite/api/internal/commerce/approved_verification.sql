-- Operator migration for the dedicated service-order database. The default
-- schema remains sandbox-only. Existing rows must satisfy the new constraint.
ALTER TABLE service_orders
    DROP CONSTRAINT IF EXISTS service_orders_mode_check,
    DROP CONSTRAINT IF EXISTS service_orders_checkout_mode,
    ADD CONSTRAINT service_orders_checkout_mode CHECK (
        mode = 'sandbox' OR (
            mode = 'production' AND offer_id = 'website-verification' AND offer_version = 1
            AND door = 'x402' AND agent_manager_run_id = '' AND currency = 'USD'
            AND x402_price_id <> ''
        )
    );
