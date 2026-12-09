"""preference_score: the operation that turns PREFERENCES.md plus an Article
into a Score from 1 to 5 and the Skipped flag (#255). Mirrors internal/ai
(ScoreWithPreferences, parsePreferenceScore, shortAnswerOptions)."""

from __future__ import annotations

import json
import re
from typing import Any, NamedTuple

from langfuse import Evaluation

# Go's strconv.Atoi grammar: optional sign, ASCII digits only.
_ATOI = re.compile(r"[+-]?[0-9]+")

# internal/ai extractJSON: the body of a Markdown code fence, if any.
_FENCE = re.compile(r"```(?:json)?\s*(.*?)\s*```", re.DOTALL)


class Answer(NamedTuple):
    score: int
    skipped: bool


def parse_answer(output: Any) -> Answer | None:
    """What Agregado would store for this task output, or None where production
    would fail the call (truncated, unparsable, out of range). The answer is
    {"score":n,"skipped":bool}; the previous prompt version's bare digit still
    parses, as not skipped, so either Langfuse version can be evaluated."""
    if not isinstance(output, dict) or output.get("finish_reason") == "length":
        return None
    text = str(output.get("text") or "")
    fenced = _FENCE.search(text)
    body = fenced.group(1) if fenced else text.strip()
    if not body.startswith("{"):
        if not _ATOI.fullmatch(body):
            return None
        score = int(body)
        return Answer(score, False) if 1 <= score <= 5 else None
    try:
        decoded = json.loads(body)
    except ValueError:
        return None
    if not isinstance(decoded, dict):
        return None
    score, skipped = decoded.get("score"), decoded.get("skipped", False)
    # Go decodes into *int and bool: a string or float score, or a non-bool
    # skipped, fails the call.
    if isinstance(score, bool) or not isinstance(score, int) or not isinstance(skipped, bool):
        return None
    return Answer(score, skipped) if 1 <= score <= 5 else None


def parse_score(output: Any) -> int | None:
    """The Score Agregado would store for this task output, or None."""
    answer = parse_answer(output)
    return answer.score if answer else None


def score_parses(*, output: Any, **kwargs: Any) -> Evaluation:
    """Code check: the answer parses into a Score from 1 to 5."""
    ok = parse_answer(output) is not None
    return Evaluation(name="score_parses", value=1 if ok else 0, data_type="BOOLEAN")


def annotated_score(expected_output: Any) -> int | None:
    """The owner's Score label on a dataset item: an integer 1-5, given bare,
    as a string, or as {"score": ...}. None when the item isn't annotated."""
    if isinstance(expected_output, dict):
        expected_output = expected_output.get("score")
    if isinstance(expected_output, bool):
        return None
    if isinstance(expected_output, int):
        label = expected_output
    elif isinstance(expected_output, str) and _ATOI.fullmatch(expected_output.strip()):
        label = int(expected_output.strip())
    else:
        return None
    return label if 1 <= label <= 5 else None


def annotated_skipped(expected_output: Any) -> bool | None:
    """The owner's Skipped label: {"skipped": true|false}. None when absent."""
    if not isinstance(expected_output, dict):
        return None
    label = expected_output.get("skipped")
    return label if isinstance(label, bool) else None


def score_agrees(*, output: Any, expected_output: Any = None, **kwargs: Any) -> Evaluation | list:
    """Agreement with the annotation: the parsed answer equals the label.
    An unannotated item gets no score, so it can't dilute the agreement rate."""
    label = annotated_score(expected_output)
    if label is None:
        return []
    score = parse_score(output)
    return Evaluation(
        name="score_agrees",
        value=1 if score == label else 0,
        data_type="BOOLEAN",
        comment=f"answered {score if score is not None else 'no Score'}, annotated {label}",
    )


def skipped_agrees(*, output: Any, expected_output: Any = None, **kwargs: Any) -> Evaluation | list:
    """Agreement with the Skipped label. Items without one get no score."""
    label = annotated_skipped(expected_output)
    if label is None:
        return []
    answer = parse_answer(output)
    answered = answer.skipped if answer else None
    return Evaluation(
        name="skipped_agrees",
        value=1 if answered == label else 0,
        data_type="BOOLEAN",
        comment=f"answered {'no answer' if answered is None else answered}, annotated {label}",
    )
