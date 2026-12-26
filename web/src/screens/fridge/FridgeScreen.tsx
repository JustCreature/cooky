import { useState } from "react";
import { StyleSheet, Text, useWindowDimensions, View } from "react-native";

import { api, type Schemas, unwrap } from "../../api/client";
import { useData } from "../../api/useData";
import { color } from "../../theme";
import { Button, Field, Note } from "../../ui/controls";
import { Pills } from "../../ui/Pills";
import { showError, showToast } from "../../ui/toast";
import { choosePhoto, toBase64 } from "./photo";
import { ProductCard } from "./ProductCard";
import { ProductForm, toScan } from "./ProductForm";
import { categories, type Category, type Stock, stocks } from "./products";
import { ShoppingCard } from "./ShoppingCard";

const all = { value: "all", label: "All" } as const;

export function FridgeScreen() {
  const roomy = useWindowDimensions().width >= 1000;
  const { data, error } = useData("fridge", () => unwrap(api.GET("/api/fridge/products")));
  const [search, setSearch] = useState("");
  const [stock, setStock] = useState<Stock | "all">("all");
  const [category, setCategory] = useState<Category | "all">("all");
  const [editing, setEditing] = useState<{ start: Schemas["ScanResult"]; scanned: boolean }>();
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
  // The category can disappear with its last product.
  const shownCategory = used.some(({ value }) => value === category) ? category : "all";
  const products = data?.filter(
    (product) =>
      (stock === "all" || product.stock_status === stock) &&
      (shownCategory === "all" || product.category === shownCategory) &&
      product.name.toLowerCase().includes(search.trim().toLowerCase()),
  );
  return (
    <View style={[styles.screen, roomy && styles.row]}>
      <View style={roomy ? styles.fill : undefined}>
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
          <Pills label="Filter by stock" options={[all, ...stocks]} value={stock} onChange={setStock} />
          {used.length > 1 && (
            <Pills label="Filter by category" options={[all, ...used]} value={shownCategory} onChange={setCategory} />
          )}
        </View>
        {error && !data && <Note>Could not load the fridge: {error}</Note>}
        {products?.length === 0 && (
          <Note>{data?.length === 0 ? "Nothing here yet. Add a product, or check something off the shopping list." : "No products match"}</Note>
        )}
        <View style={styles.grid}>
          {products?.map((product) => (
            <ProductCard key={product.id} product={product} onEdit={() => setEditing({ start: toScan(product), scanned: false })} />
          ))}
        </View>
      </View>
      <View style={roomy ? styles.side : undefined}>
        <ShoppingCard />
      </View>
      {editing && <ProductForm {...editing} products={data} onClose={() => setEditing(undefined)} />}
    </View>
  );
}

const styles = StyleSheet.create({
  screen: { gap: 16 },
  row: { flexDirection: "row", alignItems: "flex-start" },
  fill: { flex: 1, minWidth: 0 },
  side: { width: 300 },
  header: { flexDirection: "row", flexWrap: "wrap", alignItems: "center", gap: 10 },
  title: { flexGrow: 1, color: color.text, fontSize: 28, fontWeight: "700" },
  search: { flexGrow: 1, flexBasis: 160, maxWidth: 240 },
  filters: { gap: 8, paddingVertical: 12 },
  grid: { flexDirection: "row", flexWrap: "wrap", gap: 12 },
});
