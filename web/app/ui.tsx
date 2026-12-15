"use client";
import { ReactNode, useEffect, useRef } from "react";

export type Tab = "periksa" | "input" | "rekon";

export function Modal({ title, wide, onClose, children }: { title: string; wide?: boolean; onClose: () => void; children: ReactNode }) {
    const ref = useRef<HTMLDialogElement>(null);
    useEffect(() => {
        if (!ref.current?.open) ref.current?.showModal();
    }, []);
    return (
        <dialog ref={ref} className={wide ? "modal modal-wide" : "modal"} onClose={onClose}>
            <div className="card-header">
                <h2 className="card-title">{title}</h2>
                <button type="button" className="btn btn-secondary btn-sm" onClick={onClose}>Tutup</button>
            </div>
            {children}
        </dialog>
    );
}

export function BatchPicker({ value, limit, disabled, onChange }: { value: string; limit: number; disabled: boolean; onChange: (v: string) => void }) {
    return (
        <>
            <p>Mau input berapa baris? (maksimal {limit})</p>
            <div className="picker">
                {[50, 100, 250, 500, 1000, 2000].map((o) => (
                    <button key={o} type="button" disabled={disabled || o > limit} aria-pressed={Number(value) === o} onClick={() => onChange(String(o))}>
                        {o}
                    </button>
                ))}
                <button type="button" disabled={disabled || limit < 1} aria-pressed={Number(value) === limit} onClick={() => onChange(String(limit))}>
                    Maksimal ({limit})
                </button>
            </div>
            <div className="field">
                <label htmlFor="batchN">Jumlah lain</label>
                <input id="batchN" inputMode="numeric" value={value} disabled={disabled} onChange={(e) => onChange(e.target.value.replace(/\D/g, ""))} />
                {Number(value) > limit && <small>Maksimal {limit} baris.</small>}
            </div>
        </>
    );
}

export function Steps({ current, items, onSelect }: {
    current: number;
    items: { label: string; done: boolean; disabled: boolean }[];
    onSelect: (i: number) => void;
}) {
    return (
        <div className="tabs steps" role="tablist">
            {items.map((s, i) => (
                <button key={s.label} type="button" role="tab" aria-selected={current === i}
                    disabled={s.disabled} onClick={() => i !== current && onSelect(i)}>
                    {i + 1}. {s.label}{s.done && " ✓"}
                </button>
            ))}
        </div>
    );
}