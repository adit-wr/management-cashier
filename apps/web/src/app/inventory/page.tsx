"use client";

import { useQuery } from "@tanstack/react-query";
import { useMemo, useState } from "react";
import { apiFetch } from "@/lib/api";
import { useAuth } from "@/lib/auth";
import { formatDateTime, formatIDR, formatNumber, formatQty } from "@/lib/format";
import type {
  Ingredient,
  MenuItem,
  Recipe,
  StockMovement,
} from "@/lib/types";
import {
  Badge,
  Button,
  Card,
  CardHeader,
  EmptyState,
  Field,
  Icon,
  Input,
  Modal,
  Notice,
  RupiahInput,
  Select,
  Spinner,
  Stat,
  Textarea,
  cx,
  useToast,
} from "@/components/ui";

type Tab = "ingredients" | "recipes" | "movements";

const UNITS = ["g", "ml", "pcs"];

function movementTone(type: string): "ok" | "warn" | "err" | "neutral" {
  switch (type) {
    case "IN_PURCHASE":
    case "IN_VOID":
      return "ok";
    case "ADJUSTMENT":
      return "warn";
    default:
      return "neutral";
  }
}

function movementLabel(type: string): string {
  switch (type) {
    case "IN_PURCHASE":
      return "Restock";
    case "OUT_SALE":
      return "Sale";
    case "IN_VOID":
      return "Void restore";
    case "ADJUSTMENT":
      return "Adjustment";
    default:
      return type;
  }
}

export default function InventoryPage() {
  const { session, outlet } = useAuth();
  const toast = useToast();
  const canEdit = session?.role === "OWNER" || session?.role === "INVENTORY";

  const ingredients = useQuery<{ ingredients: Ingredient[] }>({
    queryKey: ["inventory", "ingredients"],
    queryFn: ({ signal }) => apiFetch("inventory", "/api/v1/ingredients", { signal }),
  });
  const recipes = useQuery<{ recipes: Recipe[] }>({
    queryKey: ["inventory", "recipes"],
    queryFn: ({ signal }) => apiFetch("inventory", "/api/v1/recipes", { signal }),
  });
  const movements = useQuery<{ movements: StockMovement[] }>({
    queryKey: ["inventory", "movements", { limit: 120 }],
    queryFn: ({ signal }) => apiFetch("inventory", "/api/v1/stock-movements?limit=120", { signal }),
  });
  const menu = useQuery<{ menu: MenuItem[] }>({
    queryKey: ["inventory", "menu", outlet],
    queryFn: ({ signal }) => apiFetch("pos", `/api/v1/menu?outlet_id=${outlet}`, { signal }),
  });

  const [tab, setTab] = useState<Tab>("ingredients");
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const [restockTarget, setRestockTarget] = useState<Ingredient | null>(null);
  const [restockQty, setRestockQty] = useState(0);
  const [restockCost, setRestockCost] = useState(0);
  const [restockNote, setRestockNote] = useState("");

  const [adjustTarget, setAdjustTarget] = useState<Ingredient | null>(null);
  const [adjustDelta, setAdjustDelta] = useState(0);
  const [adjustNote, setAdjustNote] = useState("");

  const [editTarget, setEditTarget] = useState<Ingredient | null>(null);
  const [editName, setEditName] = useState("");
  const [editSKU, setEditSKU] = useState("");
  const [editMin, setEditMin] = useState(0);

  const [createOpen, setCreateOpen] = useState(false);
  const [newName, setNewName] = useState("");
  const [newSKU, setNewSKU] = useState("");
  const [newUnit, setNewUnit] = useState("g");
  const [newStock, setNewStock] = useState(0);
  const [newMin, setNewMin] = useState(0);
  const [newCost, setNewCost] = useState(0);

  const [recipeTarget, setRecipeTarget] = useState<Recipe | null>(null);
  const [recipeLines, setRecipeLines] = useState<Array<{ ingredient_id: string; qty_required: number }>>([]);

  const ingredientList = ingredients.data?.ingredients ?? [];
  const recipeList = recipes.data?.recipes ?? [];
  const menuNames = useMemo(() => {
    const map = new Map<string, string>();
    for (const item of menu.data?.menu ?? []) map.set(item.id, item.name);
    return map;
  }, [menu.data]);

  const lowStock = ingredientList.filter((item) => item.low_stock);
  const inventoryValue = ingredientList.reduce(
    (sum, item) => sum + item.current_stock * item.avg_unit_cost,
    0,
  );

  function resetModals() {
    setRestockTarget(null);
    setAdjustTarget(null);
    setEditTarget(null);
    setRecipeTarget(null);
    setCreateOpen(false);
    setError(null);
  }

  async function reloadAll() {
    await Promise.all([ingredients.refetch(), recipes.refetch(), movements.refetch()]);
  }

  async function submitRestock() {
    if (!restockTarget) return;
    setBusy(true);
    setError(null);
    try {
      await apiFetch("inventory", `/api/v1/ingredients/${restockTarget.id}/restock`, {
        method: "POST",
        body: { qty: restockQty, unit_cost: restockCost, note: restockNote },
      });
      toast.push(`Restocked ${restockTarget.name}`);
      resetModals();
      await reloadAll();
    } catch (submitError) {
      setError(submitError instanceof Error ? submitError.message : "Restock failed");
    } finally {
      setBusy(false);
    }
  }

  async function submitAdjust() {
    if (!adjustTarget) return;
    setBusy(true);
    setError(null);
    try {
      await apiFetch("inventory", `/api/v1/ingredients/${adjustTarget.id}/adjust`, {
        method: "POST",
        body: { qty_delta: adjustDelta, note: adjustNote },
      });
      toast.push(`Adjusted ${adjustTarget.name}`);
      resetModals();
      await reloadAll();
    } catch (submitError) {
      setError(submitError instanceof Error ? submitError.message : "Adjustment failed");
    } finally {
      setBusy(false);
    }
  }

  async function submitEdit() {
    if (!editTarget) return;
    setBusy(true);
    setError(null);
    try {
      await apiFetch("inventory", `/api/v1/ingredients/${editTarget.id}`, {
        method: "PATCH",
        body: { name: editName, sku: editSKU, min_stock: editMin },
      });
      toast.push(`Updated ${editName}`);
      resetModals();
      await reloadAll();
    } catch (submitError) {
      setError(submitError instanceof Error ? submitError.message : "Update failed");
    } finally {
      setBusy(false);
    }
  }

  async function submitCreate() {
    setBusy(true);
    setError(null);
    try {
      await apiFetch("inventory", "/api/v1/ingredients", {
        method: "POST",
        body: {
          sku: newSKU,
          name: newName,
          unit: newUnit,
          current_stock: newStock,
          min_stock: newMin,
          avg_unit_cost: newCost,
        },
      });
      toast.push(`Created ${newName}`);
      setCreateOpen(false);
      setNewName("");
      setNewSKU("");
      setNewStock(0);
      setNewMin(0);
      setNewCost(0);
      await reloadAll();
    } catch (submitError) {
      setError(submitError instanceof Error ? submitError.message : "Create failed");
    } finally {
      setBusy(false);
    }
  }

  async function submitRecipe() {
    if (!recipeTarget) return;
    setBusy(true);
    setError(null);
    try {
      await apiFetch("inventory", `/api/v1/recipes/${recipeTarget.menu_id}`, {
        method: "PUT",
        body: {
          items: recipeLines
            .filter((line) => line.ingredient_id && line.qty_required > 0)
            .map((line) => ({ ingredient_id: line.ingredient_id, qty_required: line.qty_required })),
        },
      });
      toast.push("Recipe saved, menu COGS pushed to POS");
      resetModals();
      await reloadAll();
    } catch (submitError) {
      setError(submitError instanceof Error ? submitError.message : "Recipe update failed");
    } finally {
      setBusy(false);
    }
  }

  const tabs: Array<{ id: Tab; label: string; count: number }> = [
    { id: "ingredients", label: "Ingredients", count: ingredientList.length },
    { id: "recipes", label: "Recipes", count: recipeList.length },
    { id: "movements", label: "Movements", count: movements.data?.movements.length ?? 0 },
  ];

  return (
    <div className="space-y-4">
      <Card>
        <div className="grid grid-cols-2 divide-hairline sm:grid-cols-4 sm:divide-x">
          <Stat label="Ingredients" value={formatNumber(ingredientList.length)} hint="Active SKUs" />
          <Stat
            label="Low stock"
            value={formatNumber(lowStock.length)}
            hint={lowStock.length > 0 ? "Needs restock" : "All above minimum"}
            tone={lowStock.length > 0 ? "err" : "ok"}
          />
          <Stat label="Stock value" value={formatIDR(inventoryValue)} hint="Weighted average cost" />
          <Stat
            label="Recipes"
            value={formatNumber(recipeList.length)}
            hint="BOM-linked menus"
          />
        </div>
      </Card>

      {error ? <Notice tone="err">{error}</Notice> : null}

      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-1">
          {tabs.map((item) => (
            <button
              key={item.id}
              type="button"
              onClick={() => setTab(item.id)}
              className={cx(
                "flex h-8 items-center gap-1.5 rounded-md border px-2.5 text-[12px] transition-colors",
                tab === item.id
                  ? "border-ink bg-ink text-white"
                  : "border-hairline bg-white text-muted hover:border-hairlineStrong hover:text-ink",
              )}
            >
              {item.label}
              <span
                className={cx(
                  "rounded px-1 font-mono text-[10px] tabular-nums",
                  tab === item.id ? "bg-white/15 text-white" : "bg-surface2 text-muted",
                )}
              >
                {item.count}
              </span>
            </button>
          ))}
        </div>
        <div className="flex items-center gap-1.5">
          <Button size="sm" variant="ghost" icon="refresh" onClick={() => void reloadAll()}>
            Refresh
          </Button>
          {canEdit ? (
            <Button size="sm" variant="primary" icon="plus" onClick={() => setCreateOpen(true)}>
              Ingredient
            </Button>
          ) : null}
        </div>
      </div>

      {tab === "ingredients" ? (
        <Card>
          <CardHeader
            title="Ingredient stock"
            description="Quantities are integer base units. Values use weighted average cost."
          />
          {ingredients.isPending ? (
            <Spinner label="Loading ingredients" />
          ) : ingredients.error ? (
            <div className="p-4">
              <Notice tone="err">{ingredients.error.message}</Notice>
            </div>
          ) : ingredientList.length === 0 ? (
            <EmptyState icon="package" title="No ingredients" />
          ) : (
            <div className="overflow-x-auto">
              <table className="w-full text-left text-[12px]">
                <thead>
                  <tr className="border-b border-hairline text-[10px] uppercase tracking-[0.08em] text-muted">
                    <th className="px-4 py-2 font-medium">Ingredient</th>
                    <th className="px-4 py-2 font-medium">SKU</th>
                    <th className="px-4 py-2 text-right font-medium">Stock</th>
                    <th className="px-4 py-2 text-right font-medium">Minimum</th>
                    <th className="px-4 py-2 text-right font-medium">Avg cost</th>
                    <th className="px-4 py-2 text-right font-medium">Value</th>
                    <th className="px-4 py-2 font-medium">Status</th>
                    {canEdit ? <th className="px-4 py-2" /> : null}
                  </tr>
                </thead>
                <tbody>
                  {ingredientList.map((item) => (
                    <tr
                      key={item.id}
                      className="border-b border-hairline last:border-0 hover:bg-surface/60"
                    >
                      <td className="px-4 py-2">
                        <p className="font-medium text-ink">{item.name}</p>
                        <p className="font-mono text-[10px] text-muted">{item.id}</p>
                      </td>
                      <td className="px-4 py-2 font-mono text-[11px] text-muted">{item.sku}</td>
                      <td className="px-4 py-2 text-right font-mono tabular-nums text-ink">
                        {formatQty(item.current_stock, item.unit)}
                      </td>
                      <td className="px-4 py-2 text-right font-mono tabular-nums text-muted">
                        {formatQty(item.min_stock, item.unit)}
                      </td>
                      <td className="px-4 py-2 text-right font-mono tabular-nums text-muted">
                        {formatIDR(item.avg_unit_cost)}
                      </td>
                      <td className="px-4 py-2 text-right font-mono tabular-nums text-ink">
                        {formatIDR(item.current_stock * item.avg_unit_cost)}
                      </td>
                      <td className="px-4 py-2">
                        <Badge tone={item.low_stock ? "err" : "ok"}>
                          {item.low_stock ? "Low" : "Healthy"}
                        </Badge>
                      </td>
                      {canEdit ? (
                        <td className="px-4 py-2">
                          <div className="flex items-center justify-end gap-1">
                            <Button
                              size="sm"
                              variant="ghost"
                              onClick={() => {
                                setRestockTarget(item);
                                setRestockQty(0);
                                setRestockCost(item.avg_unit_cost);
                                setRestockNote("");
                              }}
                            >
                              Restock
                            </Button>
                            <Button
                              size="sm"
                              variant="ghost"
                              onClick={() => {
                                setAdjustTarget(item);
                                setAdjustDelta(0);
                                setAdjustNote("");
                              }}
                            >
                              Adjust
                            </Button>
                            <Button
                              size="sm"
                              variant="ghost"
                              onClick={() => {
                                setEditTarget(item);
                                setEditName(item.name);
                                setEditSKU(item.sku);
                                setEditMin(item.min_stock);
                              }}
                            >
                              Edit
                            </Button>
                          </div>
                        </td>
                      ) : null}
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </Card>
      ) : null}

      {tab === "recipes" ? (
        <Card>
          <CardHeader
            title="Bill of materials"
            description="Each menu is costed from its ingredients at weighted average cost."
          />
          {recipes.isPending ? (
            <Spinner label="Loading recipes" />
          ) : recipes.error ? (
            <div className="p-4">
              <Notice tone="err">{recipes.error.message}</Notice>
            </div>
          ) : recipeList.length === 0 ? (
            <EmptyState icon="scale" title="No recipes" />
          ) : (
            <ul className="divide-y divide-hairline">
              {recipeList.map((recipe) => (
                <li key={recipe.menu_id} className="px-4 py-3">
                  <div className="flex items-start justify-between gap-3">
                    <div>
                      <p className="text-[13px] font-medium text-ink">
                        {menuNames.get(recipe.menu_id) ?? recipe.menu_id}
                      </p>
                      <p className="mt-0.5 font-mono text-[11px] text-muted">{recipe.menu_id}</p>
                    </div>
                    <div className="flex items-center gap-2">
                      <div className="text-right">
                        <p className="text-[10px] uppercase tracking-[0.08em] text-muted">Unit cost</p>
                        <p className="font-mono text-[13px] tabular-nums text-ink">
                          {formatIDR(recipe.unit_cost)}
                        </p>
                      </div>
                      {canEdit ? (
                        <Button
                          size="sm"
                          variant="secondary"
                          onClick={() => {
                            setRecipeTarget(recipe);
                            setRecipeLines(
                              recipe.items.map((line) => ({
                                ingredient_id: line.ingredient_id,
                                qty_required: line.qty_required,
                              })),
                            );
                          }}
                        >
                          Edit
                        </Button>
                      ) : null}
                    </div>
                  </div>
                  <div className="mt-2 flex flex-wrap gap-1.5">
                    {recipe.items.map((line) => (
                      <span
                        key={line.ingredient_id}
                        className="inline-flex items-center gap-1 rounded border border-hairline bg-surface px-1.5 py-0.5 text-[11px] text-muted"
                      >
                        {line.ingredient_name}
                        <span className="font-mono tabular-nums text-ink">
                          {formatQty(line.qty_required, line.unit)}
                        </span>
                      </span>
                    ))}
                  </div>
                </li>
              ))}
            </ul>
          )}
        </Card>
      ) : null}

      {tab === "movements" ? (
        <Card>
          <CardHeader
            title="Stock movements"
            description="Append-only ledger of every stock change, newest first."
            actions={
              <Button size="sm" variant="ghost" icon="refresh" onClick={() => void movements.refetch()}>
                Refresh
              </Button>
            }
          />
          {movements.isPending ? (
            <Spinner label="Loading movements" />
          ) : movements.error ? (
            <div className="p-4">
              <Notice tone="err">{movements.error.message}</Notice>
            </div>
          ) : (movements.data?.movements.length ?? 0) === 0 ? (
            <EmptyState icon="inventory" title="No movements" />
          ) : (
            <div className="overflow-x-auto">
              <table className="w-full text-left text-[12px]">
                <thead>
                  <tr className="border-b border-hairline text-[10px] uppercase tracking-[0.08em] text-muted">
                    <th className="px-4 py-2 font-medium">Time</th>
                    <th className="px-4 py-2 font-medium">Ingredient</th>
                    <th className="px-4 py-2 font-medium">Type</th>
                    <th className="px-4 py-2 text-right font-medium">Delta</th>
                    <th className="px-4 py-2 text-right font-medium">Balance</th>
                    <th className="px-4 py-2 text-right font-medium">Unit cost</th>
                    <th className="px-4 py-2 font-medium">Reference</th>
                    <th className="px-4 py-2 font-medium">Note</th>
                  </tr>
                </thead>
                <tbody>
                  {(movements.data?.movements ?? []).map((movement) => (
                    <tr
                      key={movement.id}
                      className="border-b border-hairline last:border-0 hover:bg-surface/60"
                    >
                      <td className="whitespace-nowrap px-4 py-2 text-muted">
                        {formatDateTime(movement.created_at)}
                      </td>
                      <td className="px-4 py-2 text-ink">{movement.ingredient_name}</td>
                      <td className="px-4 py-2">
                        <Badge tone={movementTone(movement.movement_type)}>
                          {movementLabel(movement.movement_type)}
                        </Badge>
                      </td>
                      <td
                        className={cx(
                          "px-4 py-2 text-right font-mono tabular-nums",
                          movement.qty_delta < 0 ? "text-err" : "text-ok",
                        )}
                      >
                        {movement.qty_delta > 0 ? "+" : ""}
                        {formatNumber(movement.qty_delta)}
                      </td>
                      <td className="px-4 py-2 text-right font-mono tabular-nums text-ink">
                        {formatNumber(movement.balance_after)}
                      </td>
                      <td className="px-4 py-2 text-right font-mono tabular-nums text-muted">
                        {formatIDR(movement.unit_cost)}
                      </td>
                      <td className="max-w-[180px] truncate px-4 py-2 font-mono text-[10px] text-muted">
                        {movement.reference_id || "—"}
                      </td>
                      <td className="max-w-[200px] truncate px-4 py-2 text-muted">
                        {movement.note || "—"}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </Card>
      ) : null}

      <Modal
        open={restockTarget !== null}
        onClose={resetModals}
        title="Restock ingredient"
        description={restockTarget ? `${restockTarget.name} · current ${formatQty(restockTarget.current_stock, restockTarget.unit)}` : undefined}
        footer={
          <>
            <Button variant="ghost" onClick={resetModals}>
              Cancel
            </Button>
            <Button variant="primary" disabled={busy || restockQty <= 0} onClick={() => void submitRestock()}>
              {busy ? "Saving" : "Restock"}
            </Button>
          </>
        }
      >
        <div className="space-y-3">
          <div className="grid grid-cols-2 gap-2">
            <Field label="Quantity">
              <Input
                type="number"
                min={1}
                value={restockQty || ""}
                onChange={(event) => setRestockQty(Number.parseInt(event.target.value, 10) || 0)}
              />
            </Field>
            <Field label="Unit cost">
              <RupiahInput value={restockCost} onValueChange={setRestockCost} ariaLabel="Unit cost" />
            </Field>
          </div>
          <Field label="Note">
            <Textarea
              value={restockNote}
              onChange={(event) => setRestockNote(event.target.value)}
              rows={2}
              placeholder="Supplier invoice, delivery batch"
            />
          </Field>
        </div>
      </Modal>

      <Modal
        open={adjustTarget !== null}
        onClose={resetModals}
        title="Adjust stock"
        description={
          adjustTarget
            ? `${adjustTarget.name} · current ${formatQty(adjustTarget.current_stock, adjustTarget.unit)}`
            : undefined
        }
        footer={
          <>
            <Button variant="ghost" onClick={resetModals}>
              Cancel
            </Button>
            <Button variant="primary" disabled={busy || adjustDelta === 0} onClick={() => void submitAdjust()}>
              {busy ? "Saving" : "Apply adjustment"}
            </Button>
          </>
        }
      >
        <div className="space-y-3">
          <Field label="Quantity delta" hint="Negative reduces stock, positive adds stock.">
            <Input
              type="number"
              value={adjustDelta || ""}
              onChange={(event) => setAdjustDelta(Number.parseInt(event.target.value, 10) || 0)}
            />
          </Field>
          <Field label="Reason">
            <Textarea
              value={adjustNote}
              onChange={(event) => setAdjustNote(event.target.value)}
              rows={2}
              placeholder="Spillage, stock count correction"
            />
          </Field>
        </div>
      </Modal>

      <Modal
        open={editTarget !== null}
        onClose={resetModals}
        title="Edit ingredient"
        footer={
          <>
            <Button variant="ghost" onClick={resetModals}>
              Cancel
            </Button>
            <Button variant="primary" disabled={busy} onClick={() => void submitEdit()}>
              {busy ? "Saving" : "Save"}
            </Button>
          </>
        }
      >
        <div className="space-y-3">
          <Field label="Name">
            <Input value={editName} onChange={(event) => setEditName(event.target.value)} />
          </Field>
          <div className="grid grid-cols-2 gap-2">
            <Field label="SKU">
              <Input value={editSKU} onChange={(event) => setEditSKU(event.target.value)} />
            </Field>
            <Field label="Minimum stock">
              <Input
                type="number"
                min={0}
                value={editMin || ""}
                onChange={(event) => setEditMin(Number.parseInt(event.target.value, 10) || 0)}
              />
            </Field>
          </div>
        </div>
      </Modal>

      <Modal
        open={createOpen}
        onClose={resetModals}
        title="New ingredient"
        description="Opening stock creates an opening movement at the given cost."
        footer={
          <>
            <Button variant="ghost" onClick={resetModals}>
              Cancel
            </Button>
            <Button
              variant="primary"
              disabled={busy || !newName.trim() || !newSKU.trim()}
              onClick={() => void submitCreate()}
            >
              {busy ? "Saving" : "Create"}
            </Button>
          </>
        }
      >
        <div className="space-y-3">
          <div className="grid grid-cols-2 gap-2">
            <Field label="Name">
              <Input value={newName} onChange={(event) => setNewName(event.target.value)} />
            </Field>
            <Field label="SKU">
              <Input value={newSKU} onChange={(event) => setNewSKU(event.target.value)} />
            </Field>
          </div>
          <div className="grid grid-cols-2 gap-2">
            <Field label="Unit">
              <Select value={newUnit} onChange={(event) => setNewUnit(event.target.value)}>
                {UNITS.map((unit) => (
                  <option key={unit} value={unit}>
                    {unit}
                  </option>
                ))}
              </Select>
            </Field>
            <Field label="Average cost">
              <RupiahInput value={newCost} onValueChange={setNewCost} ariaLabel="Average cost" />
            </Field>
          </div>
          <div className="grid grid-cols-2 gap-2">
            <Field label="Opening stock">
              <Input
                type="number"
                min={0}
                value={newStock || ""}
                onChange={(event) => setNewStock(Number.parseInt(event.target.value, 10) || 0)}
              />
            </Field>
            <Field label="Minimum stock">
              <Input
                type="number"
                min={0}
                value={newMin || ""}
                onChange={(event) => setNewMin(Number.parseInt(event.target.value, 10) || 0)}
              />
            </Field>
          </div>
        </div>
      </Modal>

      <Modal
        open={recipeTarget !== null}
        onClose={resetModals}
        title="Edit recipe"
        description={
          recipeTarget
            ? `${menuNames.get(recipeTarget.menu_id) ?? recipeTarget.menu_id} · quantities in ingredient base units`
            : undefined
        }
        width="max-w-lg"
        footer={
          <>
            <Button variant="ghost" onClick={resetModals}>
              Cancel
            </Button>
            <Button
              variant="primary"
              disabled={busy || recipeLines.length === 0}
              onClick={() => void submitRecipe()}
            >
              {busy ? "Saving" : "Save recipe"}
            </Button>
          </>
        }
      >
        <div className="space-y-2">
          {recipeLines.map((line, index) => (
            <div key={index} className="flex items-end gap-2">
              <Field label={index === 0 ? "Ingredient" : " "} className="flex-1">
                <Select
                  value={line.ingredient_id}
                  onChange={(event) =>
                    setRecipeLines((current) =>
                      current.map((item, itemIndex) =>
                        itemIndex === index ? { ...item, ingredient_id: event.target.value } : item,
                      ),
                    )
                  }
                >
                  <option value="">Select ingredient</option>
                  {ingredientList.map((item) => (
                    <option key={item.id} value={item.id}>
                      {item.name} ({item.unit})
                    </option>
                  ))}
                </Select>
              </Field>
              <Field label={index === 0 ? "Qty" : " "} className="w-28">
                <Input
                  type="number"
                  min={1}
                  value={line.qty_required || ""}
                  onChange={(event) =>
                    setRecipeLines((current) =>
                      current.map((item, itemIndex) =>
                        itemIndex === index
                          ? {
                              ...item,
                              qty_required: Number.parseInt(event.target.value, 10) || 0,
                            }
                          : item,
                      ),
                    )
                  }
                />
              </Field>
              <Button
                variant="ghost"
                aria-label="Remove ingredient"
                className="mb-0.5"
                onClick={() => setRecipeLines((current) => current.filter((_, i) => i !== index))}
              >
                <Icon name="x" size={14} />
              </Button>
            </div>
          ))}
          <Button
            size="sm"
            variant="secondary"
            icon="plus"
            onClick={() => setRecipeLines((current) => [...current, { ingredient_id: "", qty_required: 0 }])}
          >
            Add ingredient
          </Button>
        </div>
      </Modal>
    </div>
  );
}
