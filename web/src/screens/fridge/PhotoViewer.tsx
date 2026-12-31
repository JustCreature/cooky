import { type MouseEvent, useLayoutEffect, useRef, useState } from "react";
import { type DimensionValue, Image, Pressable, ScrollView, StyleSheet, Text, View } from "react-native";

import { api, change, unwrap } from "../../api/client";
import { useData } from "../../api/useData";
import { color, radius } from "../../theme";
import { useCovered } from "../../timers/TimersContext";
import { Button, Note } from "../../ui/controls";
import { Icon } from "../../ui/Icon";
import { useBusy } from "../../ui/useBusy";
import { edge } from "../../ui/web";
import { choosePhoto, toBase64 } from "./photo";
import { largeUrl, pictureUrl } from "./products";
import { Overlay } from "../../ui/Overlay";

const zoom = 2.5; // enough to read the small print of a label

/** All photos of a product over the whole screen. Only the one that is shown is loaded in full size, because the iPad has little memory. */
export function PhotoViewer({ id, name, onClose }: { id: number; name: string; onClose: () => void }) {
  const covered = useCovered();
  const { data: photos, error } = useData("fridge", () => unwrap(api.GET("/api/fridge/products/{id}/photos", { params: { path: { id } } })), id);
  const [chosen, setChosen] = useState<number>(); // until somebody chooses, it is the main picture
  const [busy, run] = useBusy();
  const at = Math.max(0, photos?.findIndex((photo) => (chosen === undefined ? photo.is_main : photo.id === chosen)) ?? 0);
  const photo = photos?.[at];
  const go = (steps: number) => setChosen(photos?.[at + steps]?.id);

  const add = async () => {
    const file = await choosePhoto();
    if (!file) return;
    run(async () => {
      const body = { photo: await toBase64(file) };
      setChosen((await change("fridge", api.POST("/api/fridge/products/{id}/photos", { params: { path: { id } }, body }))).id);
    });
  };
  const makeMain = (photo: number) =>
    run(async () => {
      setChosen(photo); // it stays on the screen
      await change("fridge", api.PUT("/api/fridge/products/{id}/photos/{photo}/main", { params: { path: { id, photo } } }));
    });
  const remove = (photo: number) => {
    if (!photos || !window.confirm("Delete this photo?")) return;
    run(async () => {
      await change("fridge", api.DELETE("/api/fridge/products/{id}/photos/{photo}", { params: { path: { id, photo } } }));
      if (photos.length === 1) onClose();
      else setChosen(photos[at + 1]?.id ?? photos[at - 1]?.id);
    });
  };

  return (
    <Overlay visible onRequestClose={onClose}>
      <View role="dialog" aria-label={`Photos of ${name}`} style={[styles.screen, covered > 0 && { paddingBottom: covered }]}>
        <View style={styles.row}>
          <Text role="heading" numberOfLines={1} style={styles.title}>{name}</Text>
          {photos && photos.length > 0 && <Text role="status" style={styles.count}>{`${at + 1} of ${photos.length}`}</Text>}
          <Button label="✕" name="Close photos" onPress={onClose} />
        </View>
        <View style={styles.stage}>
          {photo && <Large key={photo.id} small={pictureUrl(photo.name)} large={photo.has_large ? largeUrl(photo.name) : undefined} />}
          {error && !photos && <Note>Could not load the photos: {error}</Note>}
          {photos?.length === 0 && <Note>No photos yet</Note>}
          {at > 0 && <Step icon="left" name="Previous photo" onPress={() => go(-1)} />}
          {photos && at < photos.length - 1 && <Step icon="right" name="Next photo" onPress={() => go(1)} />}
        </View>
        {photos && photos.length > 1 && (
          <ScrollView horizontal showsHorizontalScrollIndicator={false} style={styles.previews} contentContainerStyle={styles.row}>
            {photos.map(({ id, name, is_main }, i) => (
              <Pressable
                key={id}
                role="button"
                aria-label={`Photo ${i + 1}${is_main ? ", the main picture" : ""}`}
                aria-current={i === at}
                onPress={() => setChosen(id)}
                style={[styles.preview, i === at && styles.current]}
              >
                <Image source={{ uri: pictureUrl(name) }} style={StyleSheet.absoluteFill} />
                {is_main && <View style={styles.star}><Icon name="star" color={color.accent} size={14} /></View>}
              </Pressable>
            ))}
          </ScrollView>
        )}
        <View style={[styles.row, styles.actions]}>
          {photo && <Button label="Delete" name="Delete photo" kind="danger" disabled={busy} onPress={() => remove(photo.id)} />}
          <Button label={busy ? "Saving…" : "Add a photo"} name="Add a photo" disabled={busy} onPress={() => void add()} />
          {photo?.is_main && <Text style={styles.main}>★ Main picture</Text>}
          {photo && !photo.is_main && <Button label="Use as main picture" icon="star" kind="primary" disabled={busy} onPress={() => makeMain(photo.id)} />}
        </View>
      </View>
    </Overlay>
  );
}

function Step({ icon, name, onPress }: { icon: "left" | "right"; name: string; onPress: () => void }) {
  return (
    <Pressable role="button" aria-label={name} onPress={onPress} style={[styles.step, icon === "left" ? styles.left : styles.right]}>
      <Icon name={icon} color={color.text} size={28} />
    </Pressable>
  );
}

/** A tap makes the photo larger around that place, and another one small again. Until the large copy has arrived, the small one is there. */
function Large({ small, large }: { small: string; large?: string }) {
  const frame = useRef<HTMLDivElement>(null);
  const [near, setNear] = useState<{ x: number; y: number }>(); // parts of the width and height
  useLayoutEffect(() => {
    const { current } = frame;
    if (!near || !current) return;
    current.scrollLeft = (near.x * zoom - 0.5) * current.clientWidth;
    current.scrollTop = (near.y * zoom - 0.5) * current.clientHeight;
  }, [near]);
  const tap = (event: MouseEvent) => {
    const place = frame.current?.getBoundingClientRect();
    if (near || !place) setNear(undefined);
    else setNear({ x: (event.clientX - place.left) / place.width, y: (event.clientY - place.top) / place.height });
  };
  const size = near ? `${zoom * 100}%` : "100%";
  return (
    <div ref={frame} style={{ position: "absolute", inset: 0, overflow: near ? "auto" : "hidden" }}>
      <img
        alt={near ? "Photo, larger" : "Photo"}
        src={large ?? small}
        onClick={tap}
        style={{ display: "block", width: size, height: size, objectFit: "contain", background: large && `url(${small}) center / contain no-repeat` }}
      />
    </div>
  );
}

const styles = StyleSheet.create({
  screen: {
    flex: 1,
    gap: 10,
    paddingTop: edge("top"),
    paddingRight: edge("right"),
    paddingBottom: edge("bottom"),
    paddingLeft: edge("left"),
    backgroundColor: color.bg,
  },
  row: { flexDirection: "row", alignItems: "center", gap: 10 },
  title: { flex: 1, color: color.text, fontSize: 20, fontWeight: "700" },
  count: { color: color.muted, fontSize: 16, fontVariant: ["tabular-nums"] },
  stage: { flex: 1, minHeight: 0, justifyContent: "center", alignItems: "center" },
  step: {
    position: "absolute",
    top: "50%" as DimensionValue,
    width: 52,
    height: 64,
    marginTop: -32,
    alignItems: "center",
    justifyContent: "center",
    backgroundColor: "rgba(28, 25, 23, 0.7)",
    borderRadius: radius.card,
  },
  left: { left: 0 },
  right: { right: 0 },
  previews: { flexGrow: 0, flexShrink: 0 },
  preview: { width: 64, height: 64, overflow: "hidden", borderWidth: 2, borderColor: "transparent", borderRadius: radius.control },
  current: { borderColor: color.accent },
  star: { position: "absolute", right: 0, bottom: 0, padding: 2, backgroundColor: "rgba(28, 25, 23, 0.8)", borderTopLeftRadius: 8 },
  actions: { flexWrap: "wrap", justifyContent: "flex-end" },
  main: { color: color.accent, fontSize: 16, fontWeight: "600", paddingHorizontal: 14 },
});
