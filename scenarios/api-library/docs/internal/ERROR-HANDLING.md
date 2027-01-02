# Error handling

Source fetch, parse, and persistence failures are reported per source so one provider cannot hide the health of others. Retain the last valid snapshot on failed refresh. Do not expose upstream response bodies or secrets in errors. Optional semantic-service failure falls back to keyword search.
