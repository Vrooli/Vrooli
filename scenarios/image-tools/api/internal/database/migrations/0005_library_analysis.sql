-- These held only denormalized checkpoints. Images, tags and extracted dates
-- remain in the catalog and the versioned worker queues any missing analyses.
DROP TABLE IF EXISTS photo_thumbnail_index_item;
DROP TABLE IF EXISTS photo_thumbnail_index_run;
DROP TABLE IF EXISTS photo_metadata_reindex_item;
DROP TABLE IF EXISTS photo_metadata_reindex_run;
