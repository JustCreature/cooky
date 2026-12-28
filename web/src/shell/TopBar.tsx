import { useEffect, useRef, useState } from "react";
import { Image, Pressable, StyleSheet, Text, useWindowDimensions, View } from "react-native";

import { api, change, type Schemas, unwrap } from "../api/client";
import { useData } from "../api/useData";
import { useConnected } from "../api/useLive";
import { color, narrowWidth, phoneWidth, radius } from "../theme";
import { TimersButton } from "../timers/TimersButton";
import { Button } from "../ui/controls";
import { Icon, type IconName } from "../ui/Icon";
import { showError } from "../ui/toast";
import { AssistantControl } from "../voice/AssistantControl";
import { AccountSheet, signIn } from "./AccountSheet";
import { SpeakerSheet } from "./SpeakerSheet";

type Command = "play" | "pause" | "next" | "previous";

/** Two thirds for the music, and one for the app itself. */
export function TopBar() {
  const { width } = useWindowDimensions();
  const phone = width < phoneWidth;
  const live = useConnected();
  return (
    <View role="banner" style={styles.top}>
      <Music />
      <View style={[styles.bar, phone ? styles.small : styles.third]}>
        <AssistantControl compact={width < narrowWidth} />
        <TimersButton />
        <View role="status" aria-label={live ? "Live" : "Offline"} style={[styles.status, phone && styles.dotOnly]}>
          <View style={[styles.dot, { backgroundColor: live ? color.green : color.red }]} />
          {!phone && <Text style={styles.subtitle}>{live ? "Live" : "Offline"}</Text>}
        </View>
      </View>
    </View>
  );
}

/** The server asks Spotify what plays; every screen only shows the answer. */
function Music() {
  const { width } = useWindowDimensions();
  const narrow = width < narrowWidth;
  const phone = width < phoneWidth;
  const [sheet, setSheet] = useState<"speakers" | "accounts">();
  const { data: music } = useData("music", () => unwrap(api.GET("/api/music")));
  const connected = music?.connected ?? false;
  const accounts = music?.accounts ?? [];
  const close = () => setSheet(undefined);
  const control = (command: Command) => () => {
    change("music", api.POST("/api/music/control/{command}", { params: { path: { command } } })).catch(showError);
  };
  return (
    <View style={[styles.bar, styles.music, phone && styles.small]}>
      <Pressable
        role="button"
        aria-label="Spotify accounts"
        disabled={accounts.length === 0}
        hitSlop={2}
        onPress={() => setSheet("accounts")}
        style={styles.art}
      >
        {music?.artwork ? (
          <Image source={{ uri: music.artwork }} style={StyleSheet.absoluteFill} />
        ) : (
          <Icon name="media" color={color.muted} />
        )}
      </Pressable>
      <View style={styles.track}>
        <Text numberOfLines={1} style={styles.title}>{music?.title ?? "Nothing playing"}</Text>
        <Text numberOfLines={1} style={styles.subtitle}>{music ? describe(music) : ""}</Text>
      </View>
      {music?.configured && !connected ? (
        <Button label={phone ? "Connect" : "Connect Spotify"} name="Connect Spotify" onPress={() => (accounts.length > 0 ? setSheet("accounts") : signIn())} />
      ) : (
        <>
          {!phone && <Control icon="previous" label="Previous track" disabled={!connected} onPress={control("previous")} />}
          <Control
            icon={music?.playing ? "pause" : "play"}
            label={music?.playing ? "Pause" : "Play"}
            disabled={!connected}
            onPress={control(music?.playing ? "pause" : "play")}
          />
          <Control icon="next" label="Next track" disabled={!connected} onPress={control("next")} />
          {!narrow && <Volume value={music?.speaker.volume ?? 0} disabled={!connected || !music?.speaker.has_volume} />}
          {!phone && <Control icon="cast" label="Choose speaker" disabled={!connected} onPress={() => setSheet("speakers")} />}
        </>
      )}
      {sheet === "speakers" && (
        <SpeakerSheet account={accounts.find(({ active }) => active)?.name} onAccounts={() => setSheet("accounts")} onClose={close} />
      )}
      {sheet === "accounts" && <AccountSheet accounts={accounts} onClose={close} />}
    </View>
  );
}

function describe({ configured, connected, artist, speaker, problem }: Schemas["Music"]): string {
  if (!configured) return "Spotify is not set up";
  if (!connected) return "Spotify is not connected";
  if (problem) return problem;
  return [artist, speaker.name].filter(Boolean).join(" · ") || "Choose a speaker to start";
}

/** Sends the volume when the finger rests, because Spotify limits the number of requests. */
function Volume({ value, disabled }: { value: number; disabled: boolean }) {
  const [moved, setMoved] = useState<number>(); // undefined unless someone is changing it
  const timer = useRef<number>(undefined);
  useEffect(() => () => window.clearTimeout(timer.current), []);
  const move = (percent: number) => {
    setMoved(percent);
    window.clearTimeout(timer.current);
    timer.current = window.setTimeout(() => {
      change("music", api.PUT("/api/music/volume", { body: { percent } }))
        .catch(showError)
        .finally(() => setMoved((current) => (current === percent ? undefined : current)));
    }, 300);
  };
  return (
    <View style={[styles.volume, disabled && styles.disabled]}>
      <Icon name="volume" color={color.muted} size={18} />
      <input
        type="range"
        aria-label="Volume"
        min={0}
        max={100}
        value={moved ?? value}
        disabled={disabled}
        onChange={(event) => move(Number(event.target.value))}
        style={{ flex: 1, minWidth: 0, height: 44, margin: 0, accentColor: color.accent }}
      />
    </View>
  );
}

interface ControlProps {
  icon: IconName;
  label: string;
  disabled: boolean;
  onPress: () => void;
}

function Control({ icon, label, disabled, onPress }: ControlProps) {
  return (
    <Pressable
      role="button"
      aria-label={label}
      disabled={disabled}
      onPress={onPress}
      style={({ pressed }) => [styles.control, (disabled || pressed) && styles.disabled]}
    >
      <Icon name={icon} color={color.text} size={20} />
    </Pressable>
  );
}

const styles = StyleSheet.create({
  top: { flexDirection: "row", gap: 12 },
  music: { flex: 2, minWidth: 0 },
  third: { flex: 1, minWidth: 198 },
  small: { paddingHorizontal: 8, gap: 6 },
  bar: {
    flexDirection: "row",
    alignItems: "center",
    gap: 10,
    paddingVertical: 8,
    paddingHorizontal: 12,
    backgroundColor: color.bar,
    borderWidth: 1,
    borderColor: color.border,
    borderRadius: 16,
  },
  art: {
    width: 40,
    height: 40,
    overflow: "hidden",
    alignItems: "center",
    justifyContent: "center",
    backgroundColor: color.control,
    borderRadius: radius.control,
  },
  track: { flex: 1, minWidth: 0 },
  title: { color: color.text, fontSize: 15, fontWeight: "600" },
  subtitle: { color: color.muted, fontSize: 12 },
  control: {
    width: 44,
    height: 44,
    alignItems: "center",
    justifyContent: "center",
    backgroundColor: color.control,
    borderRadius: radius.control,
  },
  disabled: { opacity: 0.45 },
  volume: { flexDirection: "row", alignItems: "center", gap: 8, width: 130 },
  status: { flexDirection: "row", alignItems: "center", gap: 6, minWidth: 62 },
  dotOnly: { minWidth: 0 },
  dot: { width: 8, height: 8, borderRadius: 4 },
});
