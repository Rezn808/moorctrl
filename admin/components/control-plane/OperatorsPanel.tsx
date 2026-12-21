"use client";

import { useCallback, useEffect, useMemo, useState } from "react";
import { adminAPI, ControlPlaneOverview, User } from "@/lib/api";
import { Empty, Panel, extractErr } from "@/components/ui";
import {
  Badge, Btn, CheckChip, Field, FormGrid, InlineNote, TextInput, Toolbar,
} from "./shared";
import { Pencil, Plus, Trash2, Users, X } from "lucide-react";

type Props = { overview: ControlPlaneOverview };

export function OperatorsPanel({ overview }: Props) {
  const tabs = overview.catalog.console_tabs;
  const selfID = overview.operator.user_id;

  const [operators, setOperators] = useState<User[]>([]);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");

  const [formOpen, setFormOpen] = useState(false);
  const [editing, setEditing] = useState<User | null>(null);
  const [busy, setBusy] = useState("");
  const [formError, setFormError] = useState("");

  const [email, setEmail] = useState("");
  const [firstName, setFirstName] = useState("");
  const [lastName, setLastName] = useState("");
  const [password, setPassword] = useState("");
  const [isSuperAdmin, setIsSuperAdmin] = useState(false);
  const [isActive, setIsActive] = useState(true);
  const [permissions, setPermissions] = useState<string[]>(["agent:/operations"]);

  const load = useCallback(async () => {
    setLoading(true); setError("");
    try {
      const r = await adminAPI.listOperators();
      setOperators(r.data.operators || []);
    } catch (e: unknown) {
      setError(extractErr(e));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => { void load(); }, [load]);

  const tabByKey = useMemo(() => new Map(tabs.map(t => [t.key, t])), [tabs]);

  const openCreate = () => {
    setEditing(null);
    setEmail(""); setFirstName(""); setLastName(""); setPassword("");
    setIsSuperAdmin(false); setIsActive(true); setPermissions(["agent:/operations"]);
    setFormError(""); setFormOpen(true); setNotice("");
  };
  const openEdit = (op: User) => {
    setEditing(op);
    setEmail(op.email); setFirstName(op.first_name); setLastName(op.last_name); setPassword("");
    setIsSuperAdmin(op.is_super_admin); setIsActive(op.is_active);
    setPermissions(op.is_super_admin ? tabs.map(t => t.key) : [...op.console_permissions]);
    setFormError(""); setFormOpen(true); setNotice("");
  };
  const closeForm = () => { setFormOpen(false); setEditing(null); setFormError(""); };

  const togglePermission = (key: string) => {
    setPermissions(cur => cur.includes(key) ? cur.filter(k => k !== key) : [...cur, key]);
  };

  const submit = async () => {
    setBusy("submit"); setFormError("");
    try {
      if (editing) {
        const payload: Record<string, unknown> = {
          first_name: firstName, last_name: lastName, is_active: isActive,
        };
        if (!editing.is_super_admin) payload.console_permissions = permissions;
        if (password.trim()) payload.password = password;
        await adminAPI.updateOperator(editing.id, payload);
        setNotice(`Operator ${editing.email} updated.`);
      } else {
        if (!email.trim()) throw new Error("Email is required.");
        if (password.length < 8) throw new Error("Password must be at least 8 characters.");
        await adminAPI.createOperator({
          email: email.trim(), first_name: firstName, last_name: lastName, password,
          is_super_admin: isSuperAdmin,
          console_permissions: isSuperAdmin ? [] : permissions,
        });
        setNotice(`Operator ${email.trim()} created.`);
      }
      await load();
      closeForm();
    } catch (e: unknown) {
      setFormError(extractErr(e));
    } finally {
      setBusy("");
    }
  };

  const toggleActive = async (op: User) => {
    if (op.id === selfID) { setError("You cannot deactivate your own account."); return; }
    setBusy(`${op.id}:active`); setError(""); setNotice("");
    try {
      await adminAPI.updateOperator(op.id, { is_active: !op.is_active });
      setNotice(`Operator ${op.email} is now ${op.is_active ? "inactive" : "active"}.`);
      await load();
    } catch (e: unknown) {
      setError(extractErr(e));
    } finally {
      setBusy("");
    }
  };

  const remove = async (op: User) => {
    if (op.id === selfID) { setError("You cannot delete your own account."); return; }
    if (!window.confirm(`Delete operator ${op.email}? This cannot be undone.`)) return;
    setBusy(`${op.id}:delete`); setError(""); setNotice("");
    try {
      await adminAPI.deleteOperator(op.id);
      setNotice(`Operator ${op.email} deleted.`);
      await load();
    } catch (e: unknown) {
      setError(extractErr(e));
    } finally {
      setBusy("");
    }
  };

  const viewingSelf = editing?.id === selfID;

  return (
    <Panel
      title="Operators"
      subtitle="Organization members. Super-admin only. Delegated operators receive only the console tabs you grant them, and they can never grant AI permissions beyond those tabs. Adding an email that already has a moorCtlr account requires that account's current password."
      right={
        <Toolbar>
          <Badge><Users size={11} /> {operators.length} operators</Badge>
          <Btn variant="primary" onClick={openCreate}><Plus size={13} /> New operator</Btn>
        </Toolbar>
      }
    >
      {notice && <div style={{ color: "#4ade80", fontSize: 12, marginBottom: 8 }}>{notice}</div>}
      {error && <div style={{ color: "#fca5a5", fontSize: 12, marginBottom: 8, whiteSpace: "pre-wrap" }}>{error}</div>}
      {loading && operators.length === 0 && <InlineNote>Loading operators…</InlineNote>}

      {formOpen && (
        <div style={{ border: "1px solid var(--border)", borderLeft: "2px solid var(--accent)", borderRadius: 0, padding: "8px 10px", marginBottom: 8, background: "var(--tint-neutral)" }}>
          <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 10 }}>
            <strong style={{ fontSize: 13 }}>{editing ? `Edit operator · ${editing.email}` : "New operator"}</strong>
            <Btn variant="ghost" onClick={closeForm}><X size={13} /> Close</Btn>
          </div>
          {formError && <div style={{ color: "#fca5a5", fontSize: 12, marginBottom: 8, whiteSpace: "pre-wrap" }}>{formError}</div>}
          <FormGrid cols={3}>
            <Field label="Email" required>
              <TextInput value={email} type="email" maxLength={254} disabled={Boolean(editing)} onChange={e => setEmail(e.target.value)} placeholder="operator@example.com" />
            </Field>
            <Field label="First name">
              <TextInput value={firstName} maxLength={80} onChange={e => setFirstName(e.target.value)} placeholder="Ada" />
            </Field>
            <Field label="Last name">
              <TextInput value={lastName} maxLength={80} onChange={e => setLastName(e.target.value)} placeholder="Lovelace" />
            </Field>
            <Field label={editing ? "New password" : "Password"} required={!editing} hint={editing ? "Leave blank to keep the current password. Minimum 8 characters." : "Minimum 8 characters. For an existing moorCtlr account, enter its current password to add it to this organization."}>
              <TextInput value={password} type="password" maxLength={200} autoComplete="new-password" onChange={e => setPassword(e.target.value)} placeholder={editing ? "unchanged" : "••••••••"} />
            </Field>
            <Field label="Super admin" hint="Super admins implicitly hold every console tab and every AI permission grant.">
              <CheckChip checked={isSuperAdmin} onChange={() => setIsSuperAdmin(v => !v)}>
                Grant super-admin access
              </CheckChip>
            </Field>
            {editing && (
              <Field label="Status" hint={viewingSelf ? "You cannot deactivate your own account." : "Inactive operators cannot sign in."}>
                <CheckChip checked={isActive} disabled={viewingSelf} onChange={() => setIsActive(v => !v)}>
                  Account active
                </CheckChip>
              </Field>
            )}
          </FormGrid>
          <div style={{ marginTop: 10 }}>
            <div style={{ fontSize: 11, fontWeight: 700, marginBottom: 6 }}>Console permissions</div>
            {isSuperAdmin ? (
              <InlineNote>Super admins implicitly hold every console tab ({tabs.map(t => t.label).join(", ")}).</InlineNote>
            ) : (
              <div style={{ display: "flex", gap: 6, flexWrap: "wrap" }}>
                {tabs.map(tab => (
                  <CheckChip key={tab.key} checked={permissions.includes(tab.key)} onChange={() => togglePermission(tab.key)} title={tab.description}>
                    <span style={{ fontWeight: 600 }}>{tab.label}</span>
                    <span style={{ fontFamily: "var(--font-mono)", fontSize: 9, color: "var(--text-muted)" }}>{tab.key}</span>
                  </CheckChip>
                ))}
              </div>
            )}
          </div>
          <div style={{ display: "flex", gap: 8, marginTop: 8 }}>
            <Btn variant="primary" onClick={() => void submit()} disabled={busy === "submit"}>
              {busy === "submit" ? "Saving…" : editing ? "Save operator" : "Create operator"}
            </Btn>
            <Btn onClick={closeForm}>Cancel</Btn>
          </div>
        </div>
      )}

      {!loading && operators.length === 0 ? <Empty>No operator accounts found.</Empty> : (
        <div style={{ overflowX: "auto" }}>
          <table style={{ width: "100%", borderCollapse: "collapse", fontSize: 11 }}>
            <thead>
              <tr style={{ textAlign: "left", color: "var(--text-muted)" }}>
                <th style={th}>Operator</th><th style={th}>Access</th><th style={th}>Status</th><th style={th}>Actions</th>
              </tr>
            </thead>
            <tbody>
              {operators.map(op => (
                <tr key={op.id} style={{ borderTop: "1px solid var(--border)", verticalAlign: "top" }}>
                  <td style={td}>
                    <strong style={{ fontSize: 12 }}>{`${op.first_name} ${op.last_name}`.trim() || op.email}</strong>
                    {op.id === selfID && <span style={{ marginLeft: 6 }}><Badge tone="#60a5fa">you</Badge></span>}
                    <div style={{ fontSize: 10, color: "var(--text-muted)" }}>{op.email}</div>
                  </td>
                  <td style={td}>
                    {op.is_super_admin ? <Badge tone="#f87171">Super admin · all tabs</Badge> : (
                      <span style={{ display: "inline-flex", flexWrap: "wrap", gap: 4 }}>
                        {op.console_permissions.length === 0
                          ? <span style={{ color: "var(--text-muted)" }}>no console tabs</span>
                          : op.console_permissions.map(key => <Badge key={key} tone="#94a3b8">{tabByKey.get(key)?.label || key}</Badge>)}
                      </span>
                    )}
                  </td>
                  <td style={td}><Badge tone={op.is_active ? "#4ade80" : "#f87171"}>{op.is_active ? "active" : "inactive"}</Badge></td>
                  <td style={td}>
                    <div style={{ display: "flex", gap: 5, flexWrap: "wrap" }}>
                      <Btn onClick={() => openEdit(op)} disabled={busy !== ""}><Pencil size={12} /> Edit</Btn>
                      {op.id !== selfID && (
                        <>
                          <Btn onClick={() => void toggleActive(op)} disabled={busy !== ""}>{op.is_active ? "Deactivate" : "Activate"}</Btn>
                          <Btn variant="danger" onClick={() => void remove(op)} disabled={busy !== ""}><Trash2 size={12} /></Btn>
                        </>
                      )}
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </Panel>
  );
}

const th: React.CSSProperties = { padding: "4px 6px", borderBottom: "1px solid var(--border)", whiteSpace: "nowrap", fontWeight: 600 };
const td: React.CSSProperties = { padding: "4px 6px", verticalAlign: "top" };
