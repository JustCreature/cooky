import { Image, Pressable, StyleSheet, Text, View } from "react-native";

import { color, radius } from "../../theme";
import { Button } from "../../ui/controls";
import { describeOrigin } from "../../ui/origin";
import { Pills } from "../../ui/Pills";
import { emojiOf, lacksNutrition, pictureUrl, type Product, putOnList, quantityOf, setStock, stocks } from "./products";

export function ProductCard({ product, onEdit, onPhotos }: { product: Product; onEdit: () => void; onPhotos: () => void }) {
  const out = product.stock_status === "out";
  const quantity = quantityOf(product);
  return (
    <View role="group" aria-label={product.name} style={[styles.card, out && styles.out]}>
      <View style={styles.top}>
        <Pressable
          role="button"
          aria-label={`${product.photo_count > 0 ? "Photos of" : "Open"} ${product.name}`}
          onPress={product.photo_count > 0 ? onPhotos : onEdit}
          style={styles.picture}
        >
          {product.image ? (
            <Image source={{ uri: pictureUrl(product.image) }} style={StyleSheet.absoluteFill} />
          ) : (
            <Text style={styles.emoji}>{emojiOf(product.category)}</Text>
          )}
        </Pressable>
        <Pressable role="button" aria-label={`Edit ${product.name}`} onPress={onEdit} style={styles.fill}>
          <Text numberOfLines={2} style={styles.name}>{product.name}</Text>
          {quantity && <Text style={styles.quantity}>{quantity}</Text>}
          <Text style={styles.macros}>
            {lacksNutrition(product)
              ? "Add nutrition"
              : `${Math.round(product.kcal_100g)} kcal · P ${round(product.protein_100g)} F ${round(product.fat_100g)} C ${round(product.carbs_100g)}`}
          </Text>
          {!lacksNutrition(product) && <Text style={styles.origin}>{describeOrigin(product)}</Text>}
        </Pressable>
      </View>
      <View style={styles.bottom}>
        <Pills label={`Stock of ${product.name}`} options={stocks} value={product.stock_status} onChange={(value) => setStock(product, value)} />
        {product.stock_status !== "have" && (
          <Button label="" icon="cart" name={`Put ${product.name} on the shopping list`} onPress={() => putOnList(product)} />
        )}
      </View>
    </View>
  );
}

const round = (grams: number) => Math.round(grams * 10) / 10;

const styles = StyleSheet.create({
  card: {
    flexGrow: 1,
    flexBasis: 250,
    maxWidth: 380,
    padding: 12,
    gap: 10,
    backgroundColor: color.card,
    borderWidth: 1,
    borderColor: "rgba(245, 158, 11, 0.45)",
    borderRadius: radius.card,
  },
  out: { borderColor: color.border },
  top: { flexDirection: "row", alignItems: "center", gap: 12 },
  picture: {
    width: 64, // easy to hit
    height: 64,
    overflow: "hidden",
    alignItems: "center",
    justifyContent: "center",
    backgroundColor: color.control,
    borderRadius: radius.control,
  },
  emoji: { fontSize: 28 },
  fill: { flex: 1, minWidth: 0, gap: 2 },
  name: { color: color.text, fontSize: 16, fontWeight: "700" },
  quantity: { color: color.accent, fontSize: 15, fontWeight: "600" },
  macros: { color: color.muted, fontSize: 13 },
  origin: { color: color.muted, fontSize: 12 },
  bottom: { flexDirection: "row", alignItems: "center", justifyContent: "space-between", gap: 6, minHeight: 44 },
});
