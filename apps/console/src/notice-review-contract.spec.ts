/// <reference types="vite/client" />
import generated from "./lib/console-gateway.ts?raw";
import { clearPendingNoticeOperation, readPendingNoticeOperation, writePendingNoticeOperation } from "./lib/pending-operations";
import { describe, expect, it } from "vitest";

// The published wire contract keeps note optional for existing clients. The
// Console form may guide operators without narrowing this API contract.
const recordBody = generated.match(/function isRecord\(value: unknown\): value is Record<string, unknown> \{([\s\S]*?)\n\}/)?.[1];
const reviewBody = generated.match(/function isNoticeReviewRequest\(value: unknown\): value is NoticeReviewRequest \{([\s\S]*?)\n\}/)?.[1];
if (!recordBody || !reviewBody) throw new Error("Generated Notice review contract predicates are missing");
const isRecord = new Function("value", recordBody);
const checkReview = new Function("value", "isRecord", reviewBody);

describe("generated Notice review contract", () => {
  it.each([
    { input: { decision: "approved", expected_revision: 1 }, allowed: true },
    { input: { decision: "approved", note: "已核对来源", expected_revision: 1 }, allowed: true },
    { input: { decision: "rejected", expected_revision: 1 }, allowed: true },
    { input: { decision: "rejected", note: " \t ", expected_revision: 1 }, allowed: true },
    { input: { decision: "rejected", note: "与原文不符", expected_revision: 1 }, allowed: true },
  ])("classifies $input according to the review contract", ({ input, allowed }) => {
    expect(checkReview(input, isRecord)).toBe(allowed);
  });
});

const audienceBody = generated.match(/function isNoticeAudience\(value: unknown\): value is NoticeAudience \{([\s\S]*?)\n\}/)?.[1];
const distributionBody = generated.match(/function isNoticeDistributionRequest\(value: unknown\): value is NoticeDistributionRequest \{([\s\S]*?)\n\}/)?.[1];
if (!audienceBody || !distributionBody) throw new Error("Generated Notice distribution contract predicates are missing");
const isNoticeAudience = new Function("value", "isRecord", audienceBody);
const checkDistribution = new Function("value", "isRecord", "isNoticeAudience", distributionBody);

describe("generated Notice distribution contract", () => {
  it.each([
    { channel: "in_app", allowed: true },
    { channel: "email", allowed: true },
    { channel: "qq_group", allowed: true },
    { channel: "sms", allowed: false },
  ])("classifies $channel according to the distribution contract", ({ channel, allowed }) => {
    const checkAudience = (value: unknown) => isNoticeAudience(value, isRecord);
    expect(checkDistribution({ channel, audience: { kind: "all_students" }, expected_revision: 3 }, isRecord, checkAudience)).toBe(allowed);
  });

  it("recovers the original QQ distribution request metadata for the same operator", () => {
    const operation = {
      version: 1,
      operator_id: "11111111-1111-4111-8111-111111111111",
      operation: "distribution",
      idempotency_key: "idem_notice_distribution_22222222-2222-4222-8222-222222222222",
      resource_id: "33333333-3333-4333-8333-333333333333",
      target_label: "通知分发",
      distribution: { channel: "qq_group", audience: { kind: "all_students" }, expected_revision: 3 },
    } as const;
    try {
      expect(writePendingNoticeOperation(operation)).toBe(true);
      expect(readPendingNoticeOperation(operation.operator_id)).toEqual(operation);
    } finally {
      clearPendingNoticeOperation();
    }
  });
});
