# Channel Manager experience

The [index](index.json) declares Today at the root URL and the other workspace views at their hash routes. Settings also has a direct path. The [campaign journey](journeys/campaign.json) records the intended sequence, including failure recovery. Journey intent is independent of the [verification matrix](../docs/internal/TESTING.md).

Validate changes with `experience-manager spec validate channel-manager --json`.
