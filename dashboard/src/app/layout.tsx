import type { Metadata, Viewport } from "next";
import "@/styles/globals.css";
import { themeBootScript } from "@/lib/theme-script";
import { Providers } from "./providers";

export const metadata: Metadata = {
  title: { default: "ObservePilot", template: "%s · ObservePilot" },
  description: "Infrastructure observability — servers, Docker, Kubernetes, metrics, logs and alerts",
};

export const viewport: Viewport = {
  themeColor: [
    { media: "(prefers-color-scheme: dark)", color: "#0c0f14" },
    { media: "(prefers-color-scheme: light)", color: "#f5f7fa" },
  ],
};

export default function RootLayout({ children }: { children: React.ReactNode }) {
  return (
    <html lang="en" data-theme="dark" suppressHydrationWarning>
      <head>
        {/* Applies the saved theme before first paint (no flash). */}
        <script dangerouslySetInnerHTML={{ __html: themeBootScript }} />
      </head>
      <body className="antialiased">
        <Providers>{children}</Providers>
      </body>
    </html>
  );
}
