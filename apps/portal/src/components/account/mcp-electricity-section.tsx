"use client";

import { useEffect, useMemo, useRef, useState, type FormEvent } from "react";
import { useAccountConsoleUnauthorizedHandler } from "@/components/account/account-console-session";
import { Button } from "@/components/ui/button";
import { Select } from "@/components/ui/select";
import {
  bindMcpElectricity,
  electricityFeedback,
  getMcpElectricityCatalog,
  unbindMcpElectricity,
  type McpElectricityCatalogItem,
  type McpElectricityFeedback,
  type McpElectricitySummary,
} from "@/lib/api/mcp-access";

const muted = "text-sm leading-6 text-ink/70";
const field = "grid min-w-0 gap-1 font-mono text-xs text-ink/70";
const code = "break-all font-mono text-xs leading-6";
const dateFormat = new Intl.DateTimeFormat("zh-CN", { dateStyle: "medium", timeStyle: "short", timeZone: "Asia/Shanghai" });

function displayDate(value: string) {
  const timestamp = Date.parse(value);
  return Number.isNaN(timestamp) ? "—" : dateFormat.format(timestamp);
}

function isLongzihuDormBuilding(campusName: string, buildingName: string): boolean {
  const normalizedCampus = campusName.replace(/\s+/g, "");
  const normalizedBuilding = buildingName.replace(/\s+/g, "");
  return (normalizedCampus.includes("龙子湖") || normalizedCampus.includes("郑州")) &&
    /[1-8一二三四五六七八]斋/.test(normalizedBuilding);
}

function meterDisplayLabel(meter: { meter: string; label: string }) {
  if (meter.label.trim()) return meter.label.trim();
  if (meter.meter === "aircon") return "空调表";
  if (meter.meter === "lighting") return "照明表";
  return "表型待确认";
}

type CatalogState = {
  key: string;
  items: McpElectricityCatalogItem[];
  loading: boolean;
  error: McpElectricityFeedback | null;
};

const IDLE_CATALOG: CatalogState = { key: "", items: [], loading: false, error: null };

export interface McpElectricitySectionProps {
  initialSummary?: McpElectricitySummary;
  campusBound: boolean;
  campusBusy: boolean;
  onFocusCampus: () => void;
}

export function McpElectricitySection({
  initialSummary,
  campusBound,
  campusBusy,
  onFocusCampus,
}: McpElectricitySectionProps) {
  const handleUnauthorized = useAccountConsoleUnauthorizedHandler();

  const [summary, setSummary] = useState<McpElectricitySummary>(
    initialSummary ?? { provider_configured: false, account_bound: campusBound, bound: false },
  );
  const [editing, setEditing] = useState(false);

  const [campusId, setCampusId] = useState("");
  const [buildingId, setBuildingId] = useState("");
  const [floorId, setFloorId] = useState("");
  const [roomId, setRoomId] = useState("");

  const [campuses, setCampuses] = useState<CatalogState>(IDLE_CATALOG);
  const [buildings, setBuildings] = useState<CatalogState>(IDLE_CATALOG);
  const [floors, setFloors] = useState<CatalogState>(IDLE_CATALOG);
  const [rooms, setRooms] = useState<CatalogState>(IDLE_CATALOG);

  const [campusRetry, setCampusRetry] = useState(0);
  const [buildingRetry, setBuildingRetry] = useState(0);
  const [floorRetry, setFloorRetry] = useState(0);
  const [roomRetry, setRoomRetry] = useState(0);

  const [actionPending, setActionPending] = useState<"bind" | "unbind" | null>(null);
  const [statusMessage, setStatusMessage] = useState<string>("");
  const [actionError, setActionError] = useState<McpElectricityFeedback | null>(null);
  const [validationError, setValidationError] = useState<string>("");
  const inFlightRef = useRef(false);

  // Sync campus account binding changes: unbinding/rebinding invalidates prior dorm binding.
  const prevCampusBoundRef = useRef(campusBound);
  useEffect(() => {
    if (prevCampusBoundRef.current === campusBound) return;
    prevCampusBoundRef.current = campusBound;
    setSummary((current) => ({
      provider_configured: current.provider_configured,
      account_bound: campusBound,
      bound: false,
    }));
    setEditing(false);
    setCampusId("");
    setBuildingId("");
    setFloorId("");
    setRoomId("");
    setActionError(null);
    setStatusMessage("");
    setValidationError("");
  }, [campusBound]);

  const effectiveSummary = useMemo<McpElectricitySummary>(() => ({
    ...summary,
    account_bound: campusBound,
    bound: summary.provider_configured && campusBound && summary.bound,
  }), [campusBound, summary]);

  const showForm = Boolean(
    effectiveSummary.provider_configured &&
    effectiveSummary.account_bound &&
    (!effectiveSummary.bound || editing),
  );

  // Load campus options when form becomes visible.
  const campusKey = showForm ? `campus:${campusRetry}` : "";
  useEffect(() => {
    if (!campusKey) return;
    const controller = new AbortController();
    void getMcpElectricityCatalog({ level: "campus" }, controller.signal).then(
      (res) => {
        if (controller.signal.aborted) return;
        setCampuses({ key: campusKey, items: Array.isArray(res.items) ? res.items : [], loading: false, error: null });
      },
      (error: unknown) => {
        if (controller.signal.aborted || handleUnauthorized(error)) return;
        const feedback = electricityFeedback(error);
        if (feedback.code === "ELECTRICITY_NOT_CONFIGURED") {
          setSummary({ provider_configured: false, account_bound: campusBound, bound: false });
          return;
        }
        setCampuses({ key: campusKey, items: [], loading: false, error: feedback });
      },
    );
    return () => controller.abort();
  }, [campusBound, campusKey, handleUnauthorized]);

  // Load building options when campus is selected.
  const buildingKey = showForm && campusId ? `building:${campusId}:${buildingRetry}` : "";
  useEffect(() => {
    if (!buildingKey) return;
    const controller = new AbortController();
    void getMcpElectricityCatalog({ level: "building", area_id: campusId }, controller.signal).then(
      (res) => {
        if (controller.signal.aborted) return;
        setBuildings({ key: buildingKey, items: Array.isArray(res.items) ? res.items : [], loading: false, error: null });
      },
      (error: unknown) => {
        if (controller.signal.aborted || handleUnauthorized(error)) return;
        const feedback = electricityFeedback(error);
        if (feedback.code === "ELECTRICITY_NOT_CONFIGURED") {
          setSummary({ provider_configured: false, account_bound: campusBound, bound: false });
          return;
        }
        setBuildings({ key: buildingKey, items: [], loading: false, error: feedback });
      },
    );
    return () => controller.abort();
  }, [buildingKey, campusBound, campusId, handleUnauthorized]);

  // Load floor options when building is selected.
  const floorKey = showForm && campusId && buildingId ? `floor:${campusId}:${buildingId}:${floorRetry}` : "";
  useEffect(() => {
    if (!floorKey) return;
    const controller = new AbortController();
    void getMcpElectricityCatalog(
      { level: "floor", area_id: campusId, build_id: buildingId },
      controller.signal,
    ).then(
      (res) => {
        if (controller.signal.aborted) return;
        setFloors({ key: floorKey, items: Array.isArray(res.items) ? res.items : [], loading: false, error: null });
      },
      (error: unknown) => {
        if (controller.signal.aborted || handleUnauthorized(error)) return;
        const feedback = electricityFeedback(error);
        if (feedback.code === "ELECTRICITY_NOT_CONFIGURED") {
          setSummary({ provider_configured: false, account_bound: campusBound, bound: false });
          return;
        }
        setFloors({ key: floorKey, items: [], loading: false, error: feedback });
      },
    );
    return () => controller.abort();
  }, [buildingId, campusBound, campusId, floorKey, handleUnauthorized]);

  // Load room options when floor is selected.
  const roomKey = showForm && campusId && buildingId && floorId
    ? `room:${campusId}:${buildingId}:${floorId}:${roomRetry}`
    : "";
  useEffect(() => {
    if (!roomKey) return;
    const controller = new AbortController();
    void getMcpElectricityCatalog(
      { level: "room", area_id: campusId, build_id: buildingId, level_id: floorId },
      controller.signal,
    ).then(
      (res) => {
        if (controller.signal.aborted) return;
        setRooms({ key: roomKey, items: Array.isArray(res.items) ? res.items : [], loading: false, error: null });
      },
      (error: unknown) => {
        if (controller.signal.aborted || handleUnauthorized(error)) return;
        const feedback = electricityFeedback(error);
        if (feedback.code === "ELECTRICITY_NOT_CONFIGURED") {
          setSummary({ provider_configured: false, account_bound: campusBound, bound: false });
          return;
        }
        setRooms({ key: roomKey, items: [], loading: false, error: feedback });
      },
    );
    return () => controller.abort();
  }, [buildingId, campusBound, campusId, floorId, handleUnauthorized, roomKey]);

  const campusLoading = Boolean(campusKey) && campuses.key !== campusKey;
  const campusItems = useMemo(
    () => (campusKey && campuses.key === campusKey ? campuses.items : []),
    [campusKey, campuses],
  );
  const campusError = campusKey && campuses.key === campusKey ? campuses.error : null;

  const buildingLoading = Boolean(buildingKey) && buildings.key !== buildingKey;
  const buildingItems = useMemo(
    () => (buildingKey && buildings.key === buildingKey ? buildings.items : []),
    [buildingKey, buildings],
  );
  const buildingError = buildingKey && buildings.key === buildingKey ? buildings.error : null;

  const floorLoading = Boolean(floorKey) && floors.key !== floorKey;
  const floorItems = useMemo(
    () => (floorKey && floors.key === floorKey ? floors.items : []),
    [floorKey, floors],
  );
  const floorError = floorKey && floors.key === floorKey ? floors.error : null;

  const roomLoading = Boolean(roomKey) && rooms.key !== roomKey;
  const roomItems = useMemo(
    () => (roomKey && rooms.key === roomKey ? rooms.items : []),
    [roomKey, rooms],
  );
  const roomError = roomKey && rooms.key === roomKey ? rooms.error : null;

  const selectedCampus = campusItems.find((item) => item.id === campusId) ?? null;
  const selectedBuilding = buildingItems.find((item) => item.id === buildingId) ?? null;
  const selectedRoom = roomItems.find((item) => item.id === roomId) ?? null;

  const isLongzihuSingleMeter = Boolean(
    selectedCampus && selectedBuilding && isLongzihuDormBuilding(selectedCampus.name, selectedBuilding.name),
  );

  const anyBusy = campusBusy || actionPending !== null;

  const campusOptions = useMemo(() => campusItems.map((item) => ({ value: item.id, label: item.name })), [campusItems]);
  const buildingOptions = useMemo(() => buildingItems.map((item) => ({ value: item.id, label: item.name })), [buildingItems]);
  const floorOptions = useMemo(() => floorItems.map((item) => ({ value: item.id, label: item.name })), [floorItems]);
  const roomOptions = useMemo(() => roomItems.map((item) => ({ value: item.id, label: item.name })), [roomItems]);

  function handleCampusChange(next: string) {
    setCampusId(next);
    setBuildingId("");
    setFloorId("");
    setRoomId("");
    setValidationError("");
    setActionError(null);
    setStatusMessage("");
  }

  function handleBuildingChange(next: string) {
    setBuildingId(next);
    setFloorId("");
    setRoomId("");
    setValidationError("");
    setActionError(null);
    setStatusMessage("");
  }

  function handleFloorChange(next: string) {
    setFloorId(next);
    setRoomId("");
    setValidationError("");
    setActionError(null);
    setStatusMessage("");
  }

  function handleRoomChange(next: string) {
    setRoomId(next);
    setValidationError("");
    setActionError(null);
    setStatusMessage("");
  }

  async function handleBind(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (inFlightRef.current || anyBusy) return;
    if (!campusId || !buildingId || !floorId || !selectedRoom) {
      setValidationError("请按顺序完整选择校区、楼栋、楼层和房间。");
      return;
    }
    setValidationError("");
    setActionError(null);
    setStatusMessage("");
    setActionPending("bind");
    inFlightRef.current = true;
    try {
      const result = await bindMcpElectricity({
        area_id: campusId,
        build_id: buildingId,
        level_id: floorId,
        room: selectedRoom.name,
      });
      setSummary(result.electricity);
      setEditing(false);
      setStatusMessage("宿舍电表已绑定。");
    } catch (error) {
      if (!handleUnauthorized(error)) {
        const feedback = electricityFeedback(error);
        if (feedback.code === "ELECTRICITY_NOT_CONFIGURED") {
          setSummary({ provider_configured: false, account_bound: campusBound, bound: false });
        } else {
          setActionError(feedback);
        }
      }
    } finally {
      inFlightRef.current = false;
      setActionPending(null);
    }
  }

  async function handleUnbind() {
    if (inFlightRef.current || anyBusy) return;
    setValidationError("");
    setActionError(null);
    setStatusMessage("");
    setActionPending("unbind");
    inFlightRef.current = true;
    try {
      const result = await unbindMcpElectricity();
      setSummary(result.electricity);
      setEditing(false);
      setCampusId("");
      setBuildingId("");
      setFloorId("");
      setRoomId("");
      setStatusMessage("已解除宿舍电表绑定。");
    } catch (error) {
      if (!handleUnauthorized(error)) {
        const feedback = electricityFeedback(error);
        if (feedback.code === "ELECTRICITY_NOT_CONFIGURED") {
          setSummary({ provider_configured: false, account_bound: campusBound, bound: false });
        } else {
          setActionError(feedback);
        }
      }
    } finally {
      inFlightRef.current = false;
      setActionPending(null);
    }
  }

  const catalogFailure = campusError ?? buildingError ?? floorError ?? roomError;
  const retryFailedCatalog = () => {
    if (campusError) setCampusRetry((v) => v + 1);
    else if (buildingError) setBuildingRetry((v) => v + 1);
    else if (floorError) setFloorRetry((v) => v + 1);
    else if (roomError) setRoomRetry((v) => v + 1);
  };

  const dormSummaryText = effectiveSummary.dorm_label || [
    effectiveSummary.campus,
    effectiveSummary.building,
    effectiveSummary.floor,
    effectiveSummary.room,
  ].filter(Boolean).join(" · ");

  const persistentStatus = actionPending === "bind"
    ? "正在绑定宿舍电表…"
    : actionPending === "unbind"
      ? "正在解除电表绑定…"
      : statusMessage;

  return (
    <section
      aria-labelledby="mcp-electricity-title"
      data-electricity-section="true"
      className="min-w-0 scroll-mt-16 space-y-4 border-t border-line py-6"
    >
      <h2 id="mcp-electricity-title" className="font-display text-xl font-semibold tracking-tight">
        宿舍电表绑定
      </h2>

      {!effectiveSummary.provider_configured && (
        <div data-electricity-state="not_configured" className="max-w-xl space-y-2 border border-line bg-paper-raised p-4">
          <p className="text-sm font-medium text-ink">
            宿舍电表查询暂未开通
          </p>
          <p className={muted}>
            当前暂未开启宿舍电表绑定，不影响课表、成绩、空教室等其他校园功能。
          </p>
        </div>
      )}

      {effectiveSummary.provider_configured && !effectiveSummary.account_bound && (
        <div data-electricity-state="account_unbound" className="max-w-xl space-y-3 border border-line bg-paper-raised p-4">
          <p className="text-sm font-medium text-ink">
            需先绑定校园账号
          </p>
          <p className={muted}>
            绑定校园账号后即可关联本人宿舍电表。仅用于只读查询所选宿舍电量，不提供充值；解绑或重绑校园账号后需重新确认宿舍。
          </p>
          <Button type="button" variant="outline" onClick={onFocusCampus}>
            前往绑定校园账号
          </Button>
        </div>
      )}

      {effectiveSummary.provider_configured && effectiveSummary.account_bound && effectiveSummary.bound && !editing && (
        <div data-electricity-state="bound" className="max-w-xl space-y-4 border border-line bg-paper-raised p-4">
          <div className="space-y-2">
            <p className="font-mono text-xs text-ink/70">已绑定宿舍</p>
            <p className="text-base font-semibold leading-6 text-ink [overflow-wrap:anywhere]">
              {dormSummaryText || "已关联宿舍电表"}
            </p>
            {effectiveSummary.meters && effectiveSummary.meters.length > 0 && (
              <div className="flex flex-wrap gap-2">
                {effectiveSummary.meters.map((meter, index) => (
                  <span
                    key={`${meter.meter}-${index}`}
                    className="inline-flex items-center rounded-[4px] border border-line bg-paper px-2 py-0.5 font-mono text-xs text-ink"
                  >
                    {meterDisplayLabel(meter)}
                  </span>
                ))}
              </div>
            )}
            {effectiveSummary.bound_at && (
              <p className="font-mono text-xs text-ink/60">
                绑定时间：{displayDate(effectiveSummary.bound_at)}
              </p>
            )}
          </div>
          <p className={muted}>
            仅用于只读查询所选宿舍电量，不提供充值；解绑或重绑校园账号后需重新确认宿舍。
          </p>
          <div className="flex flex-wrap gap-2">
            <Button
              type="button"
              variant="outline"
              disabled={anyBusy}
              onClick={() => {
                setActionError(null);
                setStatusMessage("");
                setValidationError("");
                setEditing(true);
              }}
            >
              更换宿舍
            </Button>
            <Button
              type="button"
              variant="outline"
              disabled={anyBusy}
              onClick={() => void handleUnbind()}
            >
              解除电表绑定
            </Button>
          </div>
        </div>
      )}

      {showForm && (
        <form
          data-electricity-state={editing ? "editing" : "unbound"}
          aria-labelledby="mcp-electricity-title"
          aria-describedby={validationError ? "electricity-validation-error" : undefined}
          className="max-w-xl space-y-4"
          onSubmit={(event) => void handleBind(event)}
        >
          <p className={muted}>
            选择校区、楼栋、楼层与房间号后即可绑定。仅用于只读查询所选宿舍电量，不提供充值；解绑或重绑校园账号后需重新确认宿舍。
          </p>

          <fieldset disabled={anyBusy} className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div className={field}>
              <label id="electricity-campus-label" htmlFor="electricity-campus">校区</label>
              <Select
                id="electricity-campus"
                name="electricity_campus"
                variant="underline"
                value={campusId}
                onValueChange={handleCampusChange}
                options={campusOptions}
                placeholder={campusLoading ? "正在加载校区…" : "请选择校区"}
                emptyMessage="暂无可选校区"
                disabled={anyBusy || campusLoading || campusOptions.length === 0}
                aria-labelledby="electricity-campus-label"
              />
            </div>

            <div className={field}>
              <label id="electricity-building-label" htmlFor="electricity-building">楼栋</label>
              <Select
                id="electricity-building"
                name="electricity_building"
                variant="underline"
                searchable
                searchPlaceholder="搜索楼栋…"
                value={buildingId}
                onValueChange={handleBuildingChange}
                options={buildingOptions}
                placeholder={
                  !campusId
                    ? "请先选择校区"
                    : buildingLoading
                      ? "正在加载楼栋…"
                      : "请选择楼栋"
                }
                emptyMessage="未找到匹配楼栋"
                disabled={anyBusy || !campusId || buildingLoading || buildingOptions.length === 0}
                aria-labelledby="electricity-building-label"
              />
            </div>

            <div className={field}>
              <label id="electricity-floor-label" htmlFor="electricity-floor">楼层</label>
              <Select
                id="electricity-floor"
                name="electricity_floor"
                variant="underline"
                searchable
                searchPlaceholder="搜索楼层…"
                value={floorId}
                onValueChange={handleFloorChange}
                options={floorOptions}
                placeholder={
                  !buildingId
                    ? "请先选择楼栋"
                    : floorLoading
                      ? "正在加载楼层…"
                      : "请选择楼层"
                }
                emptyMessage="未找到匹配楼层"
                disabled={anyBusy || !buildingId || floorLoading || floorOptions.length === 0}
                aria-labelledby="electricity-floor-label"
              />
            </div>

            <div className={field}>
              <label id="electricity-room-label" htmlFor="electricity-room">房间</label>
              <Select
                id="electricity-room"
                name="electricity_room"
                variant="underline"
                searchable
                searchPlaceholder="搜索房间号…"
                value={roomId}
                onValueChange={handleRoomChange}
                options={roomOptions}
                placeholder={
                  !floorId
                    ? "请先选择楼层"
                    : roomLoading
                      ? "正在加载房间…"
                      : "请选择房间"
                }
                emptyMessage="未找到匹配房间"
                disabled={anyBusy || !floorId || roomLoading || roomOptions.length === 0}
                aria-labelledby="electricity-room-label"
              />
            </div>
          </fieldset>

          {selectedCampus && selectedBuilding && (
            <p className="border-l-2 border-accent pl-3 text-xs leading-5 text-ink/70">
              {isLongzihuSingleMeter
                ? "当前楼栋暂按单表（表型待确认）绑定，暂不区分空调表与照明表。"
                : "若该楼栋支持空调与照明分表，绑定后将自动同时关联两块电表。"}
            </p>
          )}

          {catalogFailure && (
            <div role="alert" className="space-y-2 border border-accent bg-accent/5 p-3">
              <p className="flex flex-wrap items-baseline gap-x-2 gap-y-1 text-sm font-medium text-ink">
                <span>{catalogFailure.text}</span>
                <code className={`${code} text-ink/70`}>{catalogFailure.code}</code>
              </p>
              <p className="text-xs leading-5 text-ink/65">{catalogFailure.actionHint}</p>
              <Button type="button" variant="outline" onClick={retryFailedCatalog}>
                重试加载目录
              </Button>
            </div>
          )}

          {validationError && (
            <p id="electricity-validation-error" role="alert" className="text-sm text-accent-text">
              {validationError}
            </p>
          )}

          <div className="flex flex-wrap items-center gap-2">
            <Button
              type="submit"
              disabled={anyBusy || !campusId || !buildingId || !floorId || !roomId}
            >
              {actionPending === "bind" ? "正在绑定…" : "绑定宿舍电表"}
            </Button>
            {editing && (
              <Button
                type="button"
                variant="outline"
                disabled={anyBusy}
                onClick={() => {
                  setEditing(false);
                  setValidationError("");
                  setActionError(null);
                }}
              >
                取消
              </Button>
            )}
          </div>
        </form>
      )}

      {/* Persistent live status region (single role="status", no outer aria-live) */}
      <p role="status" className={persistentStatus ? muted : "sr-only"}>
        {persistentStatus}
      </p>

      {actionError && (
        <div
          role="alert"
          data-electricity-error={actionError.code}
          className="max-w-xl space-y-2 border border-accent bg-accent/5 p-4"
        >
          <p className="flex flex-wrap items-baseline gap-x-2 gap-y-1 text-sm font-semibold text-ink">
            <span>{actionError.text}</span>
            <code className={`${code} text-ink/70`}>{actionError.code}</code>
          </p>
          <p className="text-sm leading-6 text-ink/65">{actionError.actionHint}</p>
          {actionError.candidates && actionError.candidates.length > 0 && (
            <ul className="space-y-1 pt-1 text-xs leading-5 text-ink/70">
              {actionError.candidates.map((candidate, index) => (
                <li key={`${candidate.campus}-${candidate.building}-${candidate.floor ?? ""}-${candidate.room}-${index}`}>
                  · {candidate.campus} · {candidate.building}{candidate.floor ? ` · ${candidate.floor}` : ""} · {candidate.room}
                </li>
              ))}
            </ul>
          )}
          {actionError.requestId && (
            <p className="font-mono text-xs text-ink/65">
              排查编号：<code>{actionError.requestId}</code>
            </p>
          )}
        </div>
      )}
    </section>
  );
}
