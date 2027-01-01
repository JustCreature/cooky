import { useLayoutEffect, useRef, useState } from "react";
import { Image, Pressable, ScrollView, StyleSheet, Text, View, type ViewInstance } from "react-native";

import { api, change, type Schemas, unwrap } from "../../api/client";
import { color, radius } from "../../theme";
import { Button, Field, NumberField } from "../../ui/controls";
import { Icon } from "../../ui/Icon";
import { parseAmount, readAmount } from "../../ui/numbers";
import { describeOrigin, type Origin } from "../../ui/origin";
import { Pills } from "../../ui/Pills";
import { Sheet } from "../../ui/Sheet";
import { showToast } from "../../ui/toast";
import { useBusy } from "../../ui/useBusy";
import { useChanged } from "../../ui/useChanged";
import { asPackages, fillIn, type PackageField, packageOf, quietly, recount, sizesOf, tidy } from "./package";
import { choosePhoto, toBase64 } from "./photo";
import { PhotoViewer } from "./PhotoViewer";
import { categories, type Draft, pictureUrl, type Product, stocks } from "./products";
import { changeUnit, equalTo, type Measure, plainQuantity, readQuantity, type Unit, weighedIn } from "./quantity";

const measures: readonly { value: Measure; label: string }[] = [
  { value: "g", label: "g" },
  { value: "ml", label: "ml" },
  { value: "pcs", label: "Pieces" },
  { value: "pack", label: "Packages" },
];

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
  const showsPhotos = saved !== undefined && !newImage && (image !== undefined || saved.photo_count > 0); // without a picture, all of them can show other products as well
  const [photos, setPhotos] = useState(start.photos ?? []); // to save with it, behind its picture
  const [looking, setLooking] = useState(false);
  const [numbers, setNumbers] = useState(() => typed(start.draft));
  // The quantities are text while someone types, who may also write "1.5 kg". What is at home can be packages, too.
  const { quantity: before, package_quantity: sizeBefore } = start.draft;
  const [inPackages, setInPackages] = useState(() => sizeBefore !== undefined && Boolean(saved?.in_packages ?? start.draft.in_packages)); // a scan does not know how people count it
  const [exactly, setExactly] = useState(() => (inPackages && before !== undefined && sizeBefore ? asPackages(before, sizeBefore) : undefined));
  const [home, setHome] = useState(exactly?.text ?? (before === undefined ? "" : plainQuantity(before)));
  const [pack, setPack] = useState(() => packageOf(start.draft));
  const [packed, setPacked] = useState<PackageField[]>([]); // the fields of the package that somebody has typed, in this order
  // The origin belongs to these numbers. As soon as someone types other ones, they are the person's own.
  const [origin, setOrigin] = useState<Origin & { numbers: typeof numbers }>({ ...start, numbers });
  const [fiberSource, setFiberSource] = useState(start.draft.fiber_source);
  const [fiberNow, fiberBefore] = [numbers.fiber_100g.trim(), origin.numbers.fiber_100g];
  const fiberTyped = fiberNow !== "" && (fiberBefore === "" || amountOf(fiberNow) !== amountOf(fiberBefore));
  const [busy, run] = useBusy();
  const edited = useChanged({ draft, numbers, home, inPackages, pack, photos });
  const set = (part: Partial<Draft>) => setDraft((previous) => ({ ...previous, ...part }));

  const types = useRef<ViewInstance>(null);
  useLayoutEffect(() => {
    const row = types.current as unknown as HTMLElement | null;
    const [scroller, chosen] = [row?.closest<HTMLElement>("[data-testid=types]"), row?.querySelector<HTMLElement>("[aria-checked=true]")];
    // Not scrollIntoView, which can move the whole page as well.
    if (scroller && chosen) scroller.scrollLeft = chosen.offsetLeft + (chosen.offsetWidth - scroller.offsetWidth) / 2;
  }, [draft.category]);

  const typePack = (field: PackageField) => (text: string) => {
    const order = [...packed.filter((other) => other !== field), field];
    setPacked(order);
    setPack(fillIn({ ...pack, [field]: text }, order, draft.default_unit));
  };

  const setUnit = (unit: Unit, sizes = pack) => {
    const { default_unit: before } = draft;
    const next = fillIn({ ...sizes, size: changeUnit(sizes.size, weighedIn(before), weighedIn(unit)) }, packed, unit);
    set({ default_unit: unit });
    setPack(next);
    if (!inPackages) {
      setHome(changeUnit(home, before, unit, parseAmount(sizes.weight)));
      return;
    }
    const counted = recount(home, sizesOf(pack, before), sizesOf(next, unit), exactly);
    if (!counted) return; // the form asks how much is in one
    setHome(counted.text);
    setExactly(counted.packages);
    setInPackages(counted.inPackages);
  };

  const sizes = sizesOf(pack, draft.default_unit);
  const measure: Measure = inPackages ? "pack" : draft.default_unit;
  /** What is at home, in the unit of the product. */
  const readHome = () => {
    if (!inPackages) return readQuantity(home, draft.default_unit, "At home");
    const packages = readAmount(home, "At home");
    if (packages && !sizes.package_quantity) throw new Error("How much is in one package?");
    if (home === exactly?.text && sizes.package_quantity === exactly.size) return exactly.quantity;
    return packages && packages * (sizes.package_quantity ?? 0);
  };
  const atHome = quietly(readHome);
  const measureIn = (next: Measure) => {
    if (next === measure) return;
    setInPackages(next === "pack");
    if (next === "pack") {
      const packages = atHome !== undefined && sizes.package_quantity ? asPackages(atHome, sizes.package_quantity) : undefined;
      setHome(packages?.text ?? "");
      setExactly(packages);
    } else {
      const text = !inPackages ? home : atHome === undefined ? "" : plainQuantity(atHome); // two packages are never 2 g
      set({ default_unit: next });
      setHome(changeUnit(text, draft.default_unit, next, sizes.grams_per_piece));
      setPack(fillIn({ ...pack, size: changeUnit(pack.size, weighedIn(draft.default_unit), weighedIn(next)) }, packed, next));
    }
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
      if (newImage && draft.image) setPhotos([...photos, draft.image]); // the newest one is its picture, and the others stay behind it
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
      quantity: readHome(),
      in_packages: inPackages,
      package_quantity: draft.default_unit === "pcs" ? pieces : size,
      pieces_per_package: pieces,
      grams_per_piece: readAmount(pack.weight, weightName) || undefined,
    };
    if (id) {
      await change("fridge", api.PUT("/api/fridge/products/{id}", { params: { path: { id } }, body: { ...body, package_name: start.package_name, scanned } }));
    } else {
      const saved = await change("fridge", api.POST("/api/fridge/products", { body }));
      if (products?.some((product) => product.id === saved.id)) showToast(`${saved.name} was already there and is up to date now`);
    }
    onClose();
  };
  const weightName = draft.default_unit === "ml" ? "Millilitres per piece" : "Grams per piece";
  const remove = async () => {
    if (!id || !window.confirm(`Delete ${draft.name}?`)) return;
    await change("fridge", api.DELETE("/api/fridge/products/{id}", { params: { path: { id } } }));
    onClose();
  };

  return (
    <Sheet title={id ? "Edit product" : "New product"} unsaved={scanned || edited} onClose={onClose}>
      <View style={styles.identity}>
        <Pressable
          role="button"
          aria-label={showsPhotos ? "All photos" : image ? "Another picture" : "Add a picture"}
          disabled={busy}
          onPress={() => (showsPhotos ? setLooking(true) : void takePicture())}
          style={styles.picture}
        >
          {image ? <Image aria-label="Product picture" source={{ uri: pictureUrl(image) }} style={StyleSheet.absoluteFill} /> : <Icon name="picture" color={color.muted} size={28} />}
          <Text aria-hidden style={styles.plus}>+</Text>
        </Pressable>
        <Field aria-label="Product name" placeholder="Name" value={draft.name} onChangeText={(name) => set({ name })} autoFocus={draft.name === ""} />
      </View>
      {/* On a phone, the types slide sideways. */}
      <ScrollView horizontal testID="types" showsHorizontalScrollIndicator={false} style={styles.line}>
        <View ref={types}>
          <Pills small label="Category" options={categories} value={draft.category} onChange={(category) => set({ category })} />
        </View>
      </ScrollView>
      <Pills small label="Stock" options={stocks} value={draft.stock_status} onChange={(stock_status) => set({ stock_status })} />
      <View style={styles.row}>
        <NumberField
          small
          label="One package"
          name="Package size"
          placeholder="?"
          unit={weighedIn(draft.default_unit)}
          value={pack.size}
          onChange={typePack("size")}
          onBlur={() => setPack({ ...pack, size: tidy(pack.size, weighedIn(draft.default_unit)) })}
        />
        <NumberField
          small
          label="Pieces in it"
          name="Pieces in a package"
          placeholder="?"
          missing={start.ask_pieces ? "How many are in it?" : undefined}
          value={pack.pieces}
          onChange={typePack("pieces")}
        />
        <NumberField small label="One piece" name={weightName} placeholder="?" unit={weighedIn(draft.default_unit)} value={pack.weight} onChange={typePack("weight")} />
      </View>
      <View style={styles.amount}>
        <Text numberOfLines={1} style={styles.label}>
          At home {atHome !== undefined && <Text style={styles.equal}>{equalTo(sizes, atHome, measure)}</Text>}
        </Text>
        <View style={styles.home}>
          <Field
            aria-label="Quantity at home"
            placeholder="?"
            inputMode="decimal"
            selectTextOnFocus
            value={home}
            onChangeText={setHome}
            onBlur={() => !inPackages && setHome(tidy(home, draft.default_unit))}
            style={styles.low}
          />
          <Pills
            small
            label="Unit"
            options={measures.filter(({ value }) => value !== "pack" || inPackages || sizes.package_quantity)}
            value={measure}
            onChange={measureIn}
          />
        </View>
      </View>
      <View style={styles.identity}>
        <View style={styles.fill}>
          <Text style={styles.label}>Nutrition per 100 {draft.default_unit === "ml" ? "ml" : "g"}</Text>
          {(id !== undefined || now.source !== "manual" || changed) && (
            <Text style={styles.label}>
              {describeOrigin(now)}
              {fiberSource === "estimate" && !fiberTyped && now.source !== "estimate" && " · fiber estimated"}
            </Text>
          )}
        </View>
        <Button small label="Estimate" name="Estimate nutrition" icon="sparkles" disabled={busy || draft.name.trim().length < 2} onPress={() => run(estimate)} />
      </View>
      <View style={styles.numbers}>
        {nutrition.map(({ key, label }) => (
          <NumberField small key={key} label={label} value={numbers[key]} onChange={(value) => setNumbers({ ...numbers, [key]: value })} />
        ))}
        <NumberField small label="Fiber" placeholder="?" value={numbers.fiber_100g} onChange={(fiber_100g) => setNumbers({ ...numbers, fiber_100g })} />
      </View>
      <View style={styles.identity}>
        <Field
          aria-label="Barcode"
          placeholder="Barcode (optional)"
          inputMode="numeric"
          value={draft.barcode ?? ""}
          onChangeText={(barcode) => set({ barcode: barcode.replace(/\D/g, "") })}
          style={styles.low}
        />
        <Button small label="Look up" name="Look up barcode" disabled={busy || !/^\d{8,14}$/.test(draft.barcode ?? "")} onPress={() => run(lookUp)} />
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
  row: { flexDirection: "row", gap: 12 },
  numbers: { flexDirection: "row", gap: 8 },
  identity: { flexDirection: "row", alignItems: "center", gap: 8 },
  picture: {
    width: 60,
    height: 60,
    overflow: "hidden",
    alignItems: "center",
    justifyContent: "center",
    backgroundColor: color.control,
    borderWidth: 1,
    borderColor: color.border,
    borderRadius: radius.control,
  },
  plus: {
    position: "absolute",
    right: 0,
    bottom: 0,
    width: 20,
    height: 20,
    lineHeight: 19,
    textAlign: "center",
    color: color.onAccent,
    fontSize: 16,
    fontWeight: "700",
    backgroundColor: color.accent,
    borderTopLeftRadius: 8,
  },
  fill: { flex: 1 },
  line: { flexGrow: 0, flexShrink: 0 },
  low: { minHeight: 40 },
  amount: { gap: 3 },
  home: { flexDirection: "row", alignItems: "center", gap: 10 },
  label: { color: color.muted, fontSize: 13 },
  equal: { color: color.accent },
  actions: { flexDirection: "row", justifyContent: "flex-end", gap: 10 },
});
