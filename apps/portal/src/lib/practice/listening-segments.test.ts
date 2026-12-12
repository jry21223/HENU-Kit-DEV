import { describe, expect, it } from "vitest";
import type {
  TrainingLayerDisclosure,
  TrainingListeningUnit,
  TrainingQuestionReview,
  TrainingSentenceSegment,
} from "@/lib/api/generated/training";
import {
  buildCloseReadingRows,
  listeningGroups,
  findActiveSegmentID,
  resolveQuestionAudioRange,
} from "./listening-segments";

const segments: TrainingSentenceSegment[] = [
  { segment_id: "s1", start_ms: 0, end_ms: 6898 },
  { segment_id: "s2", start_ms: 7417, end_ms: 14105 },
  { segment_id: "s3", start_ms: 14619, end_ms: 25929 },
  { segment_id: "s4", start_ms: 26350, end_ms: 31586 },
  { segment_id: "s5", start_ms: 31588, end_ms: 36318 },
];

const unit: TrainingListeningUnit = {
  unit_id: "33333333-3333-4333-8333-333333333333",
  unit_version_id: "44444444-4444-4444-8444-444444444444",
  bank_id: "55555555-5555-4555-8555-555555555555",
  bank_version_id: "66666666-6666-4666-8666-666666666666",
  content_sha256: "92aa98d9bf83c7f1532dcd2ae2169190b649b5214c13481405ce68d14a630336",
  title: "The North Wind and the Sun",
  kind: "listening",
  attributions: [],
  media: {
    asset_id: "77777777-7777-4777-8777-777777777777",
    sha256: "92aa98d9bf83c7f1532dcd2ae2169190b649b5214c13481405ce68d14a630336",
    url: "/practice-media/92aa98d9bf83c7f1532dcd2ae2169190b649b5214c13481405ce68d14a630336.mp3",
    content_type: "audio/mpeg",
    duration_ms: 36427,
  },
  questions: [
    { question_id: "q-1", question_version_id: "qv-1", content: "Q1", options: ["A", "B"] },
    { question_id: "q-2", question_version_id: "qv-2", content: "Q2", options: ["A", "B"] },
  ],
  segments,
  question_audio: [
    { question_id: "q-1", segment_ids: ["s1"] },
    { question_id: "q-2", segment_ids: ["s4", "s5"] },
  ],
};

describe("resolveQuestionAudioRange", () => {
  it("resolves a single-segment question span", () => {
    expect(resolveQuestionAudioRange(unit, "q-1")).toEqual({
      key: "question:q-1",
      kind: "question",
      start_ms: 0,
      end_ms: 6898,
      segmentIds: ["s1"],
      sentenceNumbers: [1],
    });
  });

  it("merges multi-segment question spans from first start to last end", () => {
    expect(resolveQuestionAudioRange(unit, "q-2")).toEqual({
      key: "question:q-2",
      kind: "question",
      start_ms: 26350,
      end_ms: 36318,
      segmentIds: ["s4", "s5"],
      sentenceNumbers: [4, 5],
    });
  });

  it("returns null for unknown questions or invalid segment references", () => {
    expect(resolveQuestionAudioRange(unit, "missing")).toBeNull();
    const broken: TrainingListeningUnit = {
      ...unit,
      question_audio: [{ question_id: "q-1", segment_ids: ["missing-seg"] }],
    };
    expect(resolveQuestionAudioRange(broken, "q-1")).toBeNull();
  });
});

describe("findActiveSegmentID", () => {
  it("matches the sentence covering the playback timestamp and returns null in gaps", () => {
    expect(findActiveSegmentID(segments, 0)).toBe("s1");
    expect(findActiveSegmentID(segments, 3.2)).toBe("s1");
    expect(findActiveSegmentID(segments, 7.1)).toBeNull();
    expect(findActiveSegmentID(segments, 26.5)).toBe("s4");
    expect(findActiveSegmentID(segments, 35.0)).toBe("s5");
    expect(findActiveSegmentID(segments, 36.4)).toBeNull();
  });

  it("prefers the incoming segment at a zero-gap boundary between adjacent sentences", () => {
    const touching: TrainingSentenceSegment[] = [
      { segment_id: "a", start_ms: 0, end_ms: 2000 },
      { segment_id: "b", start_ms: 2000, end_ms: 4000 },
    ];
    expect(findActiveSegmentID(touching, 1.999)).toBe("a");
    expect(findActiveSegmentID(touching, 2.0)).toBe("b");
    expect(findActiveSegmentID(touching, 4.0)).toBe("b");
  });
});

describe("buildCloseReadingRows", () => {
  const englishLayer: TrainingLayerDisclosure = {
    disclosure_id: "d-en",
    disclosed_at: "2026-11-12T12:00:00Z",
    content: {
      kind: "listening",
      layer: "english",
      segments: [
        { segment_id: "s1", text: "Sentence 1 EN." },
        { segment_id: "s2", text: "Sentence 2 EN." },
        { segment_id: "s3", text: "Sentence 3 EN." },
        { segment_id: "s4", text: "Sentence 4 EN." },
        { segment_id: "s5", text: "Sentence 5 EN." },
      ],
    },
  };

  const chineseLayer: TrainingLayerDisclosure = {
    disclosure_id: "d-zh",
    disclosed_at: "2026-11-12T12:01:00Z",
    content: {
      kind: "listening",
      layer: "chinese",
      segments: [
        { segment_id: "s1", text: "第 1 句中文。" },
        { segment_id: "s2", text: "第 2 句中文。" },
        { segment_id: "s3", text: "第 3 句中文。" },
        { segment_id: "s4", text: "第 4 句中文。" },
        { segment_id: "s5", text: "第 5 句中文。" },
      ],
    },
  };

  const reviews: TrainingQuestionReview[] = [
    {
      question_id: "q-1",
      question_version_id: "qv-1",
      expected_answer: 0,
      analysis: "A",
      error_category: "detail",
      evidence: { kind: "listening", segment_ids: ["s1"] },
    },
    {
      question_id: "q-2",
      question_version_id: "qv-2",
      expected_answer: 1,
      analysis: "B",
      error_category: "inference",
      evidence: { kind: "listening", segment_ids: ["s5"] },
    },
  ];

  it("aligns every sentence including non-evidence sentences with bilingual text and question tags", () => {
    const rows = buildCloseReadingRows(unit, [englishLayer, chineseLayer], reviews);
    expect(rows).toHaveLength(5);
    expect(rows[0]).toMatchObject({
      number: 1,
      segment: segments[0],
      englishText: "Sentence 1 EN.",
      chineseText: "第 1 句中文。",
      questionNumbers: [1],
      evidenceQuestionNumbers: [1],
    });
    expect(rows[2]).toMatchObject({
      number: 3,
      segment: segments[2],
      englishText: "Sentence 3 EN.",
      chineseText: "第 3 句中文。",
      questionNumbers: [],
      evidenceQuestionNumbers: [],
    });
    expect(rows[3]).toMatchObject({
      number: 4,
      questionNumbers: [2],
      evidenceQuestionNumbers: [],
    });
    expect(rows[4]).toMatchObject({
      number: 5,
      questionNumbers: [2],
      evidenceQuestionNumbers: [2],
    });
  });

  it("omits chineseText when only English has been revealed", () => {
    const rows = buildCloseReadingRows(unit, [englishLayer], reviews);
    expect(rows[0].englishText).toBe("Sentence 1 EN.");
    expect(rows[0].chineseText).toBeUndefined();
  });
});

it("groups only adjacent identical spans and keeps context between authored endpoints", () => {
  const questions = ["a", "b", "c", "d", "e"].map(question_id => ({ ...unit.questions[0], question_id }));
  const question_audio = [["s1", "s3"], ["s1", "s2", "s3"], ["s4"], ["s1", "s3"]]
    .map((segment_ids, i) => ({ question_id: questions[i].question_id, segment_ids }));
  const groups = listeningGroups({ ...unit, questions, question_audio });
  expect(groups.map(group => [group.first, group.last, group.range?.segmentIds])).toEqual([
    [1, 2, ["s1", "s2", "s3"]], [3, 3, ["s4"]], [4, 4, ["s1", "s2", "s3"]], [5, 5, undefined],
  ]);
});
