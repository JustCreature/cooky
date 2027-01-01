import { useState } from "react";
import { Image, Pressable, StyleSheet, Text, View } from "react-native";

import { api, change, type Schemas, unwrap } from "../../api/client";
import { color } from "../../theme";
import { Button, Field, NumberField } from "../../ui/controls";
import { parseAmount, readAmount } from "../../ui/numbers";
import { describeOrigin, type Origin } from "../../ui/origin";
import { Pills } from "../../ui/Pills";
import { Sheet } from "../../ui/Sheet";
import { showToast } from "../../ui/toast";
import { useBusy } from "../../ui/useBusy";
import { fillIn, type PackageField, packageOf } from "./package";
import { choosePhoto, toBase64 } from "./photo";
import { PhotoViewer } from "./PhotoViewer";
import { categories, type Draft, emojiOf, pictureUrl, type Product, stocks } from "./products";
import { changeUnit, exampleOf, formatQuantity, readQuantity, type Unit, weighedIn } from "./quantity";

const units = [
  { value: "g", label: "Grams" },
  { value: "ml", label: "Millilitres" },
  { value: "pcs", label: "Pieces" },
] as const;

const nutrition = [
  { key: "kcal_100g", label: "Kcal" },
  { key: "protein_100g", label: "Protein" },
  { key: "fat_100g", label: "Fat" },
  { key: "carbs_100g", label: "Carbs" },
] as const;

const empty: Draft = {
  name: "",
  category: "pantry",
  stock_status: "have",
  default_unit: "g",
  kcal_100g: 0,
  protein_100g: 0,
  fat_100g: 0,
  carbs_100g: 0,
};

type Scan = Schemas["ScanResult"];

/** What the form starts with: nothing, a product of the fridge, or something that was just scanned. */
export function toScan(product?: Product): Scan {
  if (!product) return { draft: empty, source: "manual" };
  const { id, source, confidence, updated_at: _updated, additional_info: _info, photo_count: _photos, ...draft } = product; // only what the server takes back
  return { product_id: id, draft, source, confidence };
}

const typed = (draft: Draft) => ({
  kcal_100g: show(draft.kcal_100g),
  protein_100g: show(draft.protein_100g),
  fat_100g: show(draft.fat_100g),
  carbs_100g: show(draft.carbs_100g),
  fiber_100g: draft.fiber_100g === undefined ? "" : String(draft.fiber_100g), // empty means that nobody knows it
});

interface ProductFormProps {
  start: Scan;
  /** The start comes from a scan, and not from the fridge. */
  scanned: boolean;
  /** What is in the fridge now. */
  products?: Product[];
  onClose: () => void;
}

export function ProductForm({ start, scanned, products, onClose }: ProductFormProps) {
  const id = start.product_id;
  const [draft, setDraft] = useState(start.draft);
  const saved = products?.find((product) => product.id === id);
  const [imageBefore] = useState(saved?.image);
  const newImage = draft.image !== imageBefore; // otherwise it is the one that the fridge shows now, also when somebody chooses another one meanwhile
  const image = newImage ? draft.image : saved?.image;
  const hasPhotos = saved !== undefined && saved.photo_count > 0; // also without a picture, when all of them show other products as well
  const [photos, setPhotos] = useState(start.photos ?? []); // to save with it, behind its picture
  const [looking, setLooking] = useState(false);
  const [numbers, setNumbers] = useState(() => typed(start.draft));
  // The quantities are text while someone types, because "1.5 kg" is easier than 1500.
  const [home, setHome] = useState(start.draft.quantity === undefined ? "" : formatQuantity(start.draft.quantity, start.draft.default_unit));
  const [pack, setPack] = useState(() => packageOf(start.draft));
  const [packed, setPacked] = useState<PackageField[]>([]); // the fields of the package that somebody has typed, in this order
  // The origin belongs to these numbers. As soon as someone types other ones, they are the person's own.
  const [origin, setOrigin] = useState<Origin & { numbers: typeof numbers }>({ ...start, numbers });
  const [fiberSource, setFiberSource] = useState(start.draft.fiber_source);
  const [fiberNow, fiberBefore] = [numbers.fiber_100g.trim(), origin.numbers.fiber_100g];
  const fiberTyped = fiberNow !== "" && (fiberBefore === "" || amountOf(fiberNow) !== amountOf(fiberBefore));
  const [busy, run] = useBusy();
  const set = (part: Partial<Draft>) => setDraft((previous) => ({ ...previous, ...part }));

  const typePack = (field: PackageField) => (text: string) => {
    const order = [...packed.filter((other) => other !== field), field];
    setPacked(order);
    setPack(fillIn({ ...pack, [field]: text }, order, draft.default_unit));
  };

  const setUnit = (unit: Unit, sizes = pack) => {
    const { default_unit: before } = draft;
    set({ default_unit: unit });
    setHome(changeUnit(home, before, unit, parseAmount(sizes.weight)));
    setPack(fillIn({ ...sizes, size: changeUnit(sizes.size, weighedIn(before), weighedIn(unit)) }, packed, unit));
  };

  const fill = (found: Scan) => {
    setNumbers(typed(found.draft));
    setFiberSource(found.draft.fiber_source);
    setOrigin({ ...found, numbers: typed(found.draft) });
  };
  // "shopping" means that the nutrition is unknown. Typing it, even a 0 for water, changes that. Otherwise "6,60" is still 6.6.
  const changed = nutrition.some(({ key }) => {
    const [now, before] = [numbers[key], origin.numbers[key]];
    return origin.source === "shopping" ? now.trim() !== before : amountOf(now) !== amountOf(before);
  });
  const now: Origin = changed ? { source: "manual", confidence: 100 } : { source: origin.source, confidence: origin.confidence };

  const lookUp = async () => {
    const found = await unwrap(api.POST("/api/fridge/barcode", { body: { barcode: draft.barcode ?? "" } }));
    if (found.product_id && found.product_id !== id) throw new Error(`${found.draft.name} already has this barcode`);
    setDraft({ ...found.draft, stock_status: draft.stock_status, image: draft.image ?? found.draft.image });
    if (draft.image && found.draft.image && found.draft.image !== draft.image) setPhotos([...photos, found.draft.image]);
    const { size, pieces, weight } = packageOf(found.draft);
    setUnit(found.draft.default_unit, { size: size || pack.size, pieces: pieces || pack.pieces, weight: weight || pack.weight }); // looking something up buys nothing
    fill(found);
  };
  const estimate = async () => {
    const found = await unwrap(api.POST("/api/fridge/estimate", { body: { name: draft.name } }));
    set({ category: found.draft.category });
    setUnit(found.draft.default_unit, { ...pack, weight: pack.weight || packageOf(found.draft).weight });
    fill(found);
    showToast("Typical values, please check them");
  };
  const takePicture = async () => {
    const file = await choosePhoto();
    if (!file) return;
    run(async () => {
      const { name } = await unwrap(api.POST("/api/uploads", { body: { photo: await toBase64(file) } }));
      set({ image: name });
    });
  };

  const save = async () => {
    const pieces = readAmount(pack.pieces, "Pieces in a package") || undefined;
    const size = readQuantity(pack.size, weighedIn(draft.default_unit), "One package") || undefined; // an empty package is no size
    const body: Schemas["ProductBody"] = {
      ...draft,
      source: now.source === "mixed" ? "estimate" : now.source, // "mixed" is only for dishes and days
      confidence: now.confidence,
      barcode: draft.barcode || undefined,
      image: newImage ? draft.image : undefined,
      photos,
      kcal_100g: readAmount(numbers.kcal_100g, "Kcal") ?? 0,
      protein_100g: readAmount(numbers.protein_100g, "Protein") ?? 0,
      fat_100g: readAmount(numbers.fat_100g, "Fat") ?? 0,
      carbs_100g: readAmount(numbers.carbs_100g, "Carbs") ?? 0,
      fiber_100g: readAmount(numbers.fiber_100g, "Fiber"),
      fiber_source: fiberTyped ? "manual" : fiberSource,
      quantity: readQuantity(home, draft.default_unit, "At home"),
      package_quantity: draft.default_unit === "pcs" ? pieces : size,
      pieces_per_package: pieces,
      grams_per_piece: readAmount(pack.weight, "Grams per piece") || undefined,
    };
    if (id) {
      await change("fridge", api.PUT("/api/fridge/products/{id}", { params: { path: { id } }, body: { ...body, package_name: start.package_name, scanned } }));
    } else {
      const saved = await change("fridge", api.POST("/api/fridge/products", { body }));
      if (products?.some((product) => product.id === saved.id)) showToast(`${saved.name} was already there and is up to date now`);
    }
    onClose();
  };
  const remove = async () => {
    if (!id || !window.confirm(`Delete ${draft.name}?`)) return;
    await change("fridge", api.DELETE("/api/fridge/products/{id}", { params: { path: { id } } }));
    onClose();
  };

  return (
    <Sheet title={id ? "Edit product" : "New product"} onClose={onClose}>
      <View style={styles.identity}>
        {(image || hasPhotos) && (
          <Pressable role="button" aria-label="All photos" disabled={newImage || !saved} onPress={() => setLooking(true)}>
            {image ? <Image aria-label="Product picture" source={{ uri: pictureUrl(image) }} style={styles.picture} /> : <Text style={[styles.picture, styles.emoji]}>{emojiOf(draft.category)}</Text>}
          </Pressable>
        )}
        <Field aria-label="Product name" placeholder="Name" value={draft.name} onChangeText={(name) => set({ name })} autoFocus={draft.name === ""} />
        <Button label="Picture" name="Take a picture" disabled={busy} onPress={() => void takePicture()} />
      </View>
      <Pills label="Category" options={categories} value={draft.category} onChange={(category) => set({ category })} />
      <View style={styles.row}>
        <Pills label="Stock" options={stocks} value={draft.stock_status} onChange={(stock_status) => set({ stock_status })} />
        <Pills label="Unit" options={units} value={draft.default_unit} onChange={(unit) => setUnit(unit)} />
      </View>
      <View style={styles.row}>
        <View style={styles.amount}>
          <Text style={styles.label}>At home</Text>
          <Field aria-label="Quantity at home" placeholder={exampleOf(draft.default_unit)} value={home} onChangeText={setHome} />
        </View>
        <View style={styles.amount}>
          <Text style={styles.label}>One package</Text>
          <Field aria-label="Package size" placeholder={exampleOf(weighedIn(draft.default_unit))} value={pack.size} onChangeText={typePack("size")} />
        </View>
      </View>
      <View style={styles.row}>
        <NumberField
          label="Pieces in a package"
          placeholder="?"
          missing={start.ask_pieces ? "How many are in it?" : undefined}
          value={pack.pieces}
          onChange={typePack("pieces")}
        />
        <NumberField label={draft.default_unit === "ml" ? "Millilitres per piece" : "Grams per piece"} placeholder="?" value={pack.weight} onChange={typePack("weight")} />
      </View>
      <View style={styles.identity}>
        <View style={styles.fill}>
          <Text style={styles.label}>Nutrition per 100 {draft.default_unit === "ml" ? "ml" : "g"}</Text>
          {(id !== undefined || now.source !== "manual" || changed) && <Text style={styles.label}>{describeOrigin(now)}</Text>}
        </View>
        <Button label="Estimate" name="Estimate nutrition" icon="sparkles" disabled={busy || draft.name.trim().length < 2} onPress={() => run(estimate)} />
      </View>
      <View style={styles.row}>
        {nutrition.map(({ key, label }) => (
          <NumberField key={key} label={label} value={numbers[key]} onChange={(value) => setNumbers({ ...numbers, [key]: value })} />
        ))}
        <NumberField
          label={fiberSource === "estimate" && !fiberTyped ? "Fiber (estimated)" : "Fiber"}
          placeholder="?"
          value={numbers.fiber_100g}
          onChange={(fiber_100g) => setNumbers({ ...numbers, fiber_100g })}
        />
      </View>
      <View style={styles.identity}>
        <Field
          aria-label="Barcode"
          placeholder="Barcode (optional)"
          inputMode="numeric"
          value={draft.barcode ?? ""}
          onChangeText={(barcode) => set({ barcode: barcode.replace(/\D/g, "") })}
        />
        <Button label="Look up" name="Look up barcode" disabled={busy || !/^\d{8,14}$/.test(draft.barcode ?? "")} onPress={() => run(lookUp)} />
      </View>
      <View style={styles.actions}>
        {id && (
          <Button
            label="Delete"
            name="Delete product"
            kind="danger"
            disabled={busy}
            onPress={() => run(remove)}
          />
        )}
        <Button
          label="Save"
          name="Save product"
          kind="primary"
          disabled={busy || draft.name.trim() === ""}
          onPress={() => run(save)}
        />
      </View>
      {looking && saved && <PhotoViewer {...saved} onClose={() => setLooking(false)} />}
    </Sheet>
  );
}

const show = (value?: number) => (value ? String(value) : "");

/** An empty field is 0. NaN is not equal to anything, so nonsense counts as a change. */
const amountOf = (text: string) => (text.trim() === "" ? 0 : parseAmount(text) ?? NaN);

const styles = StyleSheet.create({
  row: { flexDirection: "row", flexWrap: "wrap", gap: 12 },
  identity: { flexDirection: "row", alignItems: "center", gap: 8 },
  picture: { width: 56, height: 56, borderRadius: 8 },
  emoji: { fontSize: 26, textAlign: "center", lineHeight: 44 },
  fill: { flex: 1 },
  amount: { flexGrow: 1, flexBasis: 220, gap: 4 },
  label: { color: color.muted, fontSize: 14 },
  actions: { flexDirection: "row", justifyContent: "flex-end", gap: 10 },
});
