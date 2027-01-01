import { afterEach, describe, expect, it, vi } from "vitest";
import {
  dryRunReleaseChangeRequest,
  fetchReleaseChangeRequestStatus,
  isReleaseChangeRequestInput,
  queueReleaseChangeRequest,
  type ReleaseChangeRequestInput,
} from "./release-change-requests";

const activeID = "a".repeat(40) + "-" + "b".repeat(16);
const retainedID = "c".repeat(40) + "-" + "d".repeat(16);
const input: ReleaseChangeRequestInput = {
  operation: "replacement",
  expected_active_release_id: activeID,
  expected_active_receipt_sha256: "1".repeat(64),
  expected_retained_release_id: retainedID,
  expected_retained_receipt_sha256: "2".repeat(64),
};
const requestID = "171f1c6f-7b10-4c92-91a2-b39bf5af5302";

function jsonResponse(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

describe("Stage 4C release change typed boundary", () => {
  afterEach(() => vi.restoreAllMocks());

  it("requires exact, distinct release and receipt identities before network calls", async () => {
    expect(isReleaseChangeRequestInput(input)).toBe(true);
    expect(isReleaseChangeRequestInput({ ...input, expected_active_release_id: retainedID, expected_active_receipt_sha256: input.expected_retained_receipt_sha256 })).toBe(false);
    expect(isReleaseChangeRequestInput({ ...input, expected_active_receipt_sha256: "A".repeat(64) })).toBe(false);
    const fetchMock = vi.spyOn(globalThis, "fetch");
    expect(await dryRunReleaseChangeRequest({ ...input, expected_retained_release_id: "bad" })).toEqual({ state: "invalid", code: "INVALID_REQUEST" });
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it("posts a read-only dry-run and preserves the short confirmation TTL", async () => {
    const fetchMock = vi.spyOn(globalThis, "fetch").mockResolvedValue(
      jsonResponse({
        data: {
          ...input,
          ready: true,
          all_match: true,
          retained_release_present: true,
          current_active_release_id: activeID,
          current_active_receipt_sha256: input.expected_active_receipt_sha256,
          confirmation_token: "t".repeat(32),
          confirmation_expires_at: "2027-01-01T06:00:20Z",
        },
      }),
    );

    const result = await dryRunReleaseChangeRequest(input);
    expect(result.state).toBe("authenticated");
    expect(fetchMock).toHaveBeenCalledWith("/api/v1/library/release-change-requests/dry-run", expect.objectContaining({ method: "POST" }));
    expect(JSON.parse(String(fetchMock.mock.calls[0]?.[1]?.body))).toEqual(input);
  });

  it("sends an idempotency key and surfaces server conflict without claiming activation", async () => {
    const fetchMock = vi.spyOn(globalThis, "fetch").mockResolvedValue(
      jsonResponse({ error: { code: "IDEMPOTENCY_CONFLICT", message: "key already used" } }, 409),
    );
    const result = await queueReleaseChangeRequest({ ...input, confirmation_token: "t".repeat(32) }, "idem_release_stage4c_001");
    expect(result).toEqual({ state: "conflict", code: "IDEMPOTENCY_CONFLICT", message: "key already used" });
    expect(fetchMock.mock.calls[0]?.[1]?.headers).toMatchObject({ "Idempotency-Key": "idem_release_stage4c_001" });
  });

  it("reads sanitized request status and rejects invalid IDs locally", async () => {
    const fetchMock = vi.spyOn(globalThis, "fetch").mockResolvedValue(
      jsonResponse({ data: { request_id: requestID, status: "pending", operation: "restore" } }),
    );
    expect(await fetchReleaseChangeRequestStatus("bad-id")).toEqual({ state: "invalid", code: "INVALID_REQUEST" });
    expect(fetchMock).not.toHaveBeenCalled();
    expect(await fetchReleaseChangeRequestStatus(requestID)).toEqual({
      state: "authenticated",
      data: { request_id: requestID, status: "pending", operation: "restore" },
    });
  });
});
