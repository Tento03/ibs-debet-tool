export default function Home() {
  return (
    <main style={{ maxWidth: 880, margin: "40px auto", padding: "0 20px", lineHeight: 1.6 }}>
      <h1 style={{ fontSize: "1.5rem", marginBottom: 8 }}>
        Alat Input Massal Nota Debet IBS Sales (v0.2)
      </h1>
      <p style={{ opacity: 0.8, marginBottom: 24 }}>
        Kerangka frontend siap untuk static export ke <code>web/out</code> dan disajikan oleh server Go.
      </p>
      <ol style={{ paddingLeft: 20 }}>
        <li>Unggah file CSV/Excel, pilih cabang, dan isi nama operator</li>
        <li>Preview hasil validasi dan konfirmasi target cabang/host/database</li>
        <li>Eksekusi batch kecil (n baris per klik)</li>
        <li>Laporan dan rekonsiliasi serta unduh Excel</li>
      </ol>
    </main>
  );
}
