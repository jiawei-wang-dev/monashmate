import type { Metadata } from "next";
import "./globals.css";

export const metadata: Metadata = {
  title: "MonashMate · Campus policy assistant",
  description: "Find campus policy answers and their sources.",
};

export default function RootLayout({
  children,
}: Readonly<{ children: React.ReactNode }>) {
  return (
    <html lang="en-AU">
      <body>{children}</body>
    </html>
  );
}
