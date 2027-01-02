"""Offline paired speaker checks for a separated waveform and its restoration."""
from dataclasses import dataclass

from audio_selection import Decision, select


@dataclass(frozen=True)
class RestorationCheck:
    separated: Decision
    restored: Decision

    def __post_init__(self):
        if self.separated.channel != self.restored.channel:
            raise ValueError("restoration must retain the selected channel")

    @property
    def release(self):
        """A restored signal cannot establish eligibility for its source."""
        if not self.separated.allowed:
            return None
        return "restored" if self.restored.allowed else "separated"


def check_restoration(scores, separated, restored, voice, **thresholds):
    """Use the original ranking for both checks, with no runner-up retry."""
    return RestorationCheck(
        select(scores, separated, voice, **thresholds),
        select(scores, restored, voice, **thresholds),
    )
