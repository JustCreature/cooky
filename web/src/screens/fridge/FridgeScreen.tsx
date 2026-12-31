import { useState } from "react";
import { ScrollView, StyleSheet, Text, View } from "react-native";

import { api, type Schemas, unwrap } from "../../api/client";
import { useData } from "../../api/useData";
import { color } from "../../theme";
import { Button, Field, Note } from "../../ui/controls";
import { ClearToggles, Toggles } from "../../ui/Pills";
import { Scroller, usePanes } from "../../ui/Scroller";
import { showError, showToast } from "../../ui/toast";
import { choosePhoto, toBase64 } from "./photo";
import { PhotoViewer } from "./PhotoViewer";
import { ProductCard } from "./ProductCard";
import { ProductForm, toScan } from "./ProductForm";
import { categories, type Category, type Product, type Stock, stocks } from "./products";
import { ShoppingCard } from "./ShoppingCard";

const asOption = <T extends string>({ value, label, tint }: { value: T; label: string; tint?: string }) => ({ id: value, title: label, tint });

export function FridgeScreen() {
  const panes = usePanes();
  const { data, error } = useData("fridge", () => unwrap(api.GET("/api/fridge/products")));
  const [search, setSearch] = useState("");
  const [stock, setStock] = useState<Stock[]>([]);
  const [picked, setPicked] = useState<Category[]>([]);
  const [editing, setEditing] = useState<{ start: Schemas["ScanResult"]; scanned: boolean }>();
  const [looking, setLooking] = useState<Product>(); // at its photos
  const [scanning, setScanning] = useState(false);
  const scan = async () => {
    const file = await choosePhoto();
    if (!file) return;
    setScanning(true);
    try {
      const found = await unwrap(api.POST("/api/fridge/scan", { body: { photo: await toBase64(file) } }));
      setEditing({ start: found, scanned: true });
      if (found.product_id) showToast(`Already in the fridge: ${found.draft.name}`);
    } catch (error) {
      showError(error);
    } finally {
      setScanning(false);
    }
  };

  const used = categories.filter(({ value }) => data?.some((product) => product.category === value));
  const types = picked.filter((type) => used.some(({ value }) => value === type)); // a type can disappear with its last product
  const products = data?.filter(
    (product) =>
      (stock.length === 0 || stock.includes(product.stock_status)) &&
      (types.length === 0 || types.includes(product.category)) &&
      product.name.toLowerCase().includes(search.trim().toLowerCase()),
  );
  return (
    <View style={[styles.screen, panes && styles.row]}>
      <View style={panes ? styles.fill : undefined}>
        <View style={styles.header}>
          <Text role="heading" style={styles.title}>Virtual Fridge</Text>
          <Field aria-label="Search products" placeholder="Search" value={search} onChangeText={setSearch} style={styles.search} />
          <Button label="Add product" onPress={() => setEditing({ start: toScan(), scanned: false })} />
          <Button
            label={scanning ? "Reading…" : "Scan"}
            name="Scan product"
            icon="scan"
            kind="primary"
            disabled={scanning}
            onPress={() => void scan()}
          />
        </View>
        <View style={styles.filters}>
          <Toggles small label="Filter by quantity" options={stocks.map(asOption)} chosen={stock} onChange={setStock} />
          <ClearToggles name="Show every quantity" disabled={stock.length === 0} onPress={() => setStock([])} />
          {used.length > 1 && (
            <>
              {/* In a narrow window, they slide sideways. */}
              <ScrollView horizontal showsHorizontalScrollIndicator={false} style={styles.types}>
                <Toggles small label="Filter by type" options={used.map(asOption)} chosen={types} onChange={setPicked} />
              </ScrollView>
              <ClearToggles name="Show every type" disabled={types.length === 0} onPress={() => setPicked([])} />
            </>
          )}
        </View>
        <Scroller>
          {error && !data && <Note>Could not load the fridge: {error}</Note>}
          {products?.length === 0 && (
            <Note>{data?.length === 0 ? "Nothing here yet. Add a product, or check something off the shopping list." : "No products match"}</Note>
          )}
          <View style={styles.grid}>
            {products?.map((product) => (
              <ProductCard
                key={product.id}
                product={product}
                onEdit={() => setEditing({ start: toScan(product), scanned: false })}
                onPhotos={() => setLooking(product)}
              />
            ))}
          </View>
        </Scroller>
      </View>
      <View style={panes ? styles.side : undefined}>
        <ShoppingCard />
      </View>
      {editing && <ProductForm {...editing} products={data} onClose={() => setEditing(undefined)} />}
      {looking && <PhotoViewer {...looking} onClose={() => setLooking(undefined)} />}
    </View>
  );
}

const styles = StyleSheet.create({
  screen: { gap: 16 },
  row: { flex: 1, flexDirection: "row" },
  fill: { flex: 1, minWidth: 0 },
  side: { width: 300 },
  header: { flexDirection: "row", flexWrap: "wrap", alignItems: "center", gap: 10 },
  title: { flexGrow: 1, color: color.text, fontSize: 28, fontWeight: "700" },
  search: { flexGrow: 1, flexBasis: 160, maxWidth: 240 },
  filters: { flexDirection: "row", alignItems: "center", gap: 4, paddingVertical: 10 },
  types: { flexShrink: 1, flexGrow: 0 },
  grid: { flexDirection: "row", flexWrap: "wrap", gap: 12 },
});
