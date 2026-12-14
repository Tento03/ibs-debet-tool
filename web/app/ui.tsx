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
    const options = [...[5, 10, 25, 50].filter((n) => n < limit), limit].filter((n) => n > 0);
    return (
        <>
            <p>Mau input berapa baris?</p>
            <div className="picker">
                {options.map((n) => (
                    <button key={n} type="button" disabled={disabled} aria-pressed={Number(value) === n} onClick={() => onChange(String(n))}>
                        {n === limit ? `Maksimal (${n})` : n}
                    </button>
                ))}
            </div>
            <div className="field">
                <label htmlFor="batchN">Jumlah lain</label>
                <input id="batchN" inputMode="numeric" value={value} disabled={disabled} onChange={(e) => onChange(e.target.value.replace(/\D/g, ""))} />
                {Number(value) > limit && <small>Maksimal {limit} baris.</small>}
            </div>
        </>
    );
}