import type { Metadata } from "next";
import "./globals.css";

export const metadata: Metadata = {
  title: "Alat Input Massal Nota Debet IBS Sales",
  description:
    "Alat internal untuk unggah, preview, eksekusi batch, dan rekonsiliasi nota debet IBS Sales.",
};

export default function RootLayout({
  children,
}: Readonly<{
  children: React.ReactNode;
}>) {
  return (
    <html lang="id">
      <body>{children}</body>
    </html>
  );
}
