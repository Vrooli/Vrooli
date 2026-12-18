-- Campaign IDs are public opaque strings. Keep existing UUIDs unchanged on the wire.
DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM pg_attribute
        WHERE attrelid = 'deployment_campaigns'::regclass
          AND attname = 'id' AND atttypid = 'uuid'::regtype AND NOT attisdropped
    ) THEN
        ALTER TABLE deployment_campaigns ALTER COLUMN id DROP DEFAULT;
        ALTER TABLE deployment_campaigns ALTER COLUMN id TYPE TEXT USING id::text;
        ALTER TABLE deployment_campaigns ALTER COLUMN id SET DEFAULT uuid_generate_v4()::text;
    END IF;
END $$;
