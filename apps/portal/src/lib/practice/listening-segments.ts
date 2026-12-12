import type {
  TrainingLayerDisclosure,
  TrainingListeningUnit,
  TrainingQuestionReview,
  TrainingSentenceSegment,
} from "@/lib/api/generated/training";

export type ListeningPlaybackRange = {
  key: string;
  kind: "question" | "sentence";
  start_ms: number;
  end_ms: number;
  segmentIds: string[];
  sentenceNumbers: number[];
};

export type CloseReadingRow = {
  number: number;
  segment: TrainingSentenceSegment;
  englishText?: string;
  chineseText?: string;
  questionNumbers: number[];
  evidenceQuestionNumbers: number[];
};

export function resolveQuestionAudioRange(
  unit: TrainingListeningUnit,
  questionID: string
): ListeningPlaybackRange | null {
  const entries = unit.question_audio?.filter(item => item.question_id === questionID);
  if (entries?.length !== 1 || !entries[0].segment_ids.length || !unit.segments) return null;
  const indexes = entries[0].segment_ids.map(id => unit.segments.findIndex(segment => segment.segment_id === id));
  if (indexes.some((index, i) => index < 0 || (i > 0 && index <= indexes[i - 1]))) return null;

  const first = indexes[0];
  const span = unit.segments.slice(first, indexes[indexes.length - 1] + 1);
  if (span.some(({ start_ms, end_ms }, i) => !Number.isInteger(start_ms) || !Number.isInteger(end_ms) ||
    start_ms < (span[i - 1]?.end_ms ?? 0) || end_ms <= start_ms || end_ms > unit.media.duration_ms)) return null;
  return {
    key: `question:${questionID}`,
    kind: "question",
    start_ms: span[0].start_ms,
    end_ms: span[span.length - 1].end_ms,
    segmentIds: span.map(segment => segment.segment_id),
    sentenceNumbers: span.map((_, index) => first + index + 1),
  };
}

export function listeningGroups(unit: TrainingListeningUnit) {
  const groups: { first: number; last: number; range: ListeningPlaybackRange | null }[] = [];
  unit.questions.forEach((question, index) => {
    const range = resolveQuestionAudioRange(unit, question.question_id);
    const previous = groups.at(-1);
    if (range && previous?.range?.start_ms === range.start_ms && previous.range.end_ms === range.end_ms) {
      previous.last = index + 1;
    } else {
      groups.push({ first: index + 1, last: index + 1, range });
    }
  });
  return groups;
}

export function sentencePlaybackRange(
  segment: TrainingSentenceSegment,
  sentenceNumber: number
): ListeningPlaybackRange {
  return {
    key: `sentence:${segment.segment_id}`,
    kind: "sentence",
    start_ms: segment.start_ms,
    end_ms: segment.end_ms,
    segmentIds: [segment.segment_id],
    sentenceNumbers: [sentenceNumber],
  };
}

export function findActiveSegmentID(
  segments: readonly TrainingSentenceSegment[],
  currentTimeSec: number
): string | null {
  if (!Number.isFinite(currentTimeSec) || currentTimeSec < 0) return null;
  const ms = currentTimeSec * 1000;
  for (let index = 0; index < segments.length; index++) {
    const segment = segments[index];
    const next = segments[index + 1];
    const touchesNext = Boolean(next && next.start_ms === segment.end_ms);
    if (ms >= segment.start_ms && (touchesNext ? ms < segment.end_ms : ms <= segment.end_ms)) {
      return segment.segment_id;
    }
  }
  return null;
}

export function buildCloseReadingRows(
  unit: TrainingListeningUnit,
  layers: readonly TrainingLayerDisclosure[],
  reviewQuestions: readonly TrainingQuestionReview[]
): CloseReadingRow[] {
  const englishTextByID = new Map<string, string>();
  const chineseTextByID = new Map<string, string>();

  for (const disclosure of layers) {
    if (disclosure.content.kind !== "listening") continue;
    const target = disclosure.content.layer === "english" ? englishTextByID : chineseTextByID;
    for (const seg of disclosure.content.segments) {
      target.set(seg.segment_id, seg.text);
    }
  }

  const questionNumberByID = new Map<string, number>();
  unit.questions.forEach((question, index) => {
    questionNumberByID.set(question.question_id, index + 1);
  });

  const questionNumbersBySegment = new Map<string, number[]>();
  for (const item of unit.question_audio ?? []) {
    const qNumber = questionNumberByID.get(item.question_id);
    if (!qNumber) continue;
    for (const segID of item.segment_ids) {
      const list = questionNumbersBySegment.get(segID) ?? [];
      if (!list.includes(qNumber)) list.push(qNumber);
      questionNumbersBySegment.set(segID, list);
    }
  }

  const evidenceNumbersBySegment = new Map<string, number[]>();
  for (const review of reviewQuestions) {
    if (review.evidence.kind !== "listening") continue;
    const qNumber = questionNumberByID.get(review.question_id);
    if (!qNumber) continue;
    for (const segID of review.evidence.segment_ids) {
      const list = evidenceNumbersBySegment.get(segID) ?? [];
      if (!list.includes(qNumber)) list.push(qNumber);
      evidenceNumbersBySegment.set(segID, list);
    }
  }

  return (unit.segments ?? []).map((segment, index) => ({
    number: index + 1,
    segment,
    englishText: englishTextByID.get(segment.segment_id),
    chineseText: chineseTextByID.get(segment.segment_id),
    questionNumbers: questionNumbersBySegment.get(segment.segment_id) ?? [],
    evidenceQuestionNumbers: evidenceNumbersBySegment.get(segment.segment_id) ?? [],
  }));
}
