"use client";

import { forwardRef, useEffect, useId, useImperativeHandle, useRef, useState } from "react";
import { ErrorBanner } from "@/components/data-state";
import { Button } from "@/components/ui/button";
import { Select } from "@/components/ui/select";
import type { TrainingMedia, TrainingSentenceSegment } from "@/lib/api/generated/training";
import { findActiveSegmentID, type ListeningPlaybackRange } from "@/lib/practice/listening-segments";

export type PlaybackSelection = { range: ListeningPlaybackRange; loop: boolean };
export type PlaybackClockState = { segmentID: string | null; playing: boolean };
export type ListeningAudioHandle = {
  playRange: (range: ListeningPlaybackRange, loop: boolean) => void;
  stopPlayback: () => void;
};

const SPEED_OPTIONS = [
  { value: "0.75", label: "0.75×" },
  { value: "1", label: "1×" },
  { value: "1.25", label: "1.25×" },
  { value: "1.5", label: "1.5×" },
  { value: "2", label: "2×" },
] as const;

const ListeningAudio = forwardRef<
  ListeningAudioHandle,
  {
    media: TrainingMedia;
    segments: readonly TrainingSentenceSegment[];
    onSelection: (selection: PlaybackSelection | null) => void;
    onClockStateChange?: (state: PlaybackClockState) => void;
  }
>(function ListeningAudio({ media, segments, onSelection, onClockStateChange }, ref) {
  const speedLabelID = useId();
  const audioRef = useRef<HTMLAudioElement>(null);
  const selection = useRef<PlaybackSelection | null>(null);
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null);
  const clockRef = useRef<PlaybackClockState>({ segmentID: null, playing: false });
  const segmentsRef = useRef(segments);
  const onClockStateRef = useRef(onClockStateChange);
  const [active, setActive] = useState<PlaybackSelection | null>(null);
  const [speed, setSpeed] = useState("1");
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    segmentsRef.current = segments;
    onClockStateRef.current = onClockStateChange;
  }, [segments, onClockStateChange]);

  function clearTimer() {
    if (timer.current !== null) clearTimeout(timer.current);
    timer.current = null;
  }

  function syncClockState(segmentID: string | null, playing: boolean) {
    if (clockRef.current.segmentID === segmentID && clockRef.current.playing === playing) return;
    const next = { segmentID, playing };
    clockRef.current = next;
    onClockStateRef.current?.(next);
  }

  function updateClockFromAudio() {
    const audio = audioRef.current;
    if (!audio || audio.ended || !audio.getAttribute("src")) {
      syncClockState(null, false);
      return;
    }
    syncClockState(findActiveSegmentID(segmentsRef.current, audio.currentTime), !audio.paused && !audio.ended);
  }

  function select(next: PlaybackSelection | null) {
    clearTimer();
    selection.current = next;
    setActive(next);
    onSelection(next);
  }

  function armBoundary() {
    clearTimer();
    updateClockFromAudio();
    const audio = audioRef.current;
    const current = selection.current;
    if (!audio || !current || audio.paused || audio.seeking) return;
    const end = current.range.end_ms / 1000;
    const remaining = (end - audio.currentTime) / audio.playbackRate;
    // Media timeupdate is intentionally coarse (often 250ms). Re-arm against
    // the actual media clock after play, seek and speed changes. A small guard
    // absorbs timer jitter before the next sentence can start.
    if (remaining <= 0.012) {
      if (current.loop) {
        audio.currentTime = current.range.start_ms / 1000;
        syncClockState(findActiveSegmentID(segmentsRef.current, audio.currentTime), !audio.paused);
      } else {
        audio.pause();
        audio.currentTime = end;
        select(null);
        syncClockState(findActiveSegmentID(segmentsRef.current, end), false);
      }
      return;
    }
    timer.current = setTimeout(armBoundary, Math.max(1, (remaining - 0.01) * 1000));
  }

  useImperativeHandle(ref, () => ({
    playRange(range, loop) {
      const audio = audioRef.current;
      if (!audio) return;
      if (range.start_ms < 0 || range.end_ms <= range.start_ms || range.end_ms > media.duration_ms) {
        setError("这段音频暂时无法定位，请重新打开训练后重试。");
        return;
      }
      const chosen: PlaybackSelection = { range, loop };
      select(chosen);
      audio.currentTime = range.start_ms / 1000;
      syncClockState(null, false);
      void audio.play().then(() => {
        if (selection.current === chosen) {
          setError(null);
          armBoundary();
        }
      }).catch(() => {
        if (selection.current !== chosen) return;
        select(null);
        syncClockState(null, false);
        setError("音频未能开始播放，请使用播放器的播放按钮重试。");
      });
    },
    stopPlayback() {
      audioRef.current?.pause();
      select(null);
    },
  }));

  useEffect(() => {
    const audio = audioRef.current;
    if (audio && !audio.getAttribute("src")) {
      audio.src = media.url;
      audio.load();
    }
    const hide = () => {
      if (document.hidden) audio?.pause();
    };
    document.addEventListener("visibilitychange", hide);
    return () => {
      document.removeEventListener("visibilitychange", hide);
      if (timer.current !== null) clearTimeout(timer.current);
      selection.current = null;
      clockRef.current = { segmentID: null, playing: false };
      if (audio) {
        audio.pause();
        audio.removeAttribute("src");
        audio.load();
      }
    };
  }, [media.url]);

  function failed() {
    select(null);
    syncClockState(null, false);
    const unsupported =
      audioRef.current?.error?.code === MediaError.MEDIA_ERR_SRC_NOT_SUPPORTED ||
      audioRef.current?.error?.code === MediaError.MEDIA_ERR_DECODE;
    setError(
      unsupported
        ? "音频暂时无法播放。请检查网络后重试；若仍失败，请使用支持 MP3 的浏览器打开这次训练。"
        : "音频暂时无法播放，请检查网络后重试。"
    );
  }

  const stopPlaybackLabel = active?.range.kind === "question" ? "停止本题循环" : "停止单句循环";
  const statusText = active
    ? active.loop
      ? active.range.kind === "question"
        ? "本题循环已开启，可暂停或停止循环。"
        : "单句循环已开启，可暂停或停止循环。"
      : active.range.kind === "question"
        ? "本题音频将在本段末尾暂停。"
        : "本句播放将在句末暂停。"
    : null;

  return (
    <section
      aria-label="听力音频"
      className="mt-4 grid items-center gap-x-5 gap-y-2 border border-ink/20 bg-paper-raised p-3 dark:border-line md:grid-cols-[minmax(0,1fr)_auto] md:p-4"
    >
      <audio
        ref={audioRef}
        controls
        preload="metadata"
        src={media.url}
        className="w-full [color-scheme:light] dark:[color-scheme:dark]"
        aria-label="听力音频播放器"
        onPlay={armBoundary}
        onPause={() => {
          clearTimer();
          updateClockFromAudio();
        }}
        onEnded={() => {
          if (selection.current?.loop) {
            const audio = audioRef.current!;
            audio.currentTime = selection.current.range.start_ms / 1000;
            void audio.play().catch(failed);
          } else {
            select(null);
            syncClockState(null, false);
          }
        }}
        onSeeking={clearTimer}
        onSeeked={() => {
          const audio = audioRef.current!;
          const current = selection.current;
          if (
            current &&
            (audio.currentTime < current.range.start_ms / 1000 - 0.02 ||
              audio.currentTime >= current.range.end_ms / 1000)
          ) {
            select(null);
          }
          armBoundary();
        }}
        onRateChange={() => {
          const rate = audioRef.current?.playbackRate || 1;
          setSpeed(String(rate));
          armBoundary();
        }}
        onTimeUpdate={armBoundary}
        onError={failed}
        onPlaying={() => setError(null)}
      />
      <div className="flex flex-wrap items-center gap-2.5 border-t border-line pt-2 md:border-l md:border-t-0 md:pl-5 md:pt-0">
        <div className="flex min-h-11 items-center gap-2.5 text-xs text-ink/70">
          <span id={speedLabelID} className="shrink-0 font-mono">播放速度</span>
          <Select
            aria-labelledby={speedLabelID}
            value={speed}
            onValueChange={(nextValue) => {
              const rate = Number(nextValue);
              if (audioRef.current && Number.isFinite(rate)) {
                audioRef.current.playbackRate = rate;
                setSpeed(String(rate));
              }
            }}
            options={SPEED_OPTIONS}
            triggerClassName="w-24 border-ink/25 bg-paper font-mono text-xs dark:border-line"
            popoverClassName="bg-paper-raised dark:border-line"
          />
        </div>
        {active?.loop && (
          <Button
            type="button"
            size="sm"
            variant="outline"
            className="border-ink/30 bg-paper dark:border-line"
            onClick={() => { audioRef.current?.pause(); select(null); }}
          >
            {stopPlaybackLabel}
          </Button>
        )}
      </div>
      {statusText && (
        <p role="status" className="col-span-full border-t border-line pt-2 font-mono text-xs leading-5 text-ink/70">
          {statusText}
        </p>
      )}
      {error && (
        <ErrorBanner
          className="col-span-full mt-2"
          message={error}
          onRetry={() => {
            setError(null);
            select(null);
            audioRef.current?.load();
          }}
        />
      )}
    </section>
  );
});

export default ListeningAudio;
