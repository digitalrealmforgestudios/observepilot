// Operating-system icons from the react-icons library (Simple Icons brand set
// for distributions, Font Awesome for Windows, Lucide fallback).

import type { IconType } from "react-icons";
import { FaWindows } from "react-icons/fa";
import {
  SiAlmalinux,
  SiAlpinelinux,
  SiAmazonwebservices,
  SiApple,
  SiArchlinux,
  SiCentos,
  SiDebian,
  SiFedora,
  SiLinux,
  SiOpensuse,
  SiRedhat,
  SiRockylinux,
  SiUbuntu,
} from "react-icons/si";
import { Server } from "lucide-react";

export function osFamily(os?: string, platform?: string): "linux" | "darwin" | "windows" | "other" {
  const s = `${os ?? ""} ${platform ?? ""}`.toLowerCase();
  if (s.includes("darwin") || s.includes("mac")) return "darwin";
  if (s.includes("windows")) return "windows";
  if (s.includes("linux") || /ubuntu|debian|centos|rhel|redhat|fedora|alpine|rocky|alma|amazon|suse|arch/.test(s)) return "linux";
  return "other";
}

const DISTROS: [RegExp, IconType][] = [
  [/ubuntu/, SiUbuntu],
  [/debian/, SiDebian],
  [/centos/, SiCentos],
  [/rocky/, SiRockylinux],
  [/alma/, SiAlmalinux],
  [/fedora/, SiFedora],
  [/rhel|redhat|red hat/, SiRedhat],
  [/alpine/, SiAlpinelinux],
  [/amazon|amzn/, SiAmazonwebservices],
  [/suse/, SiOpensuse],
  [/arch/, SiArchlinux],
];

export function OsIcon({ os, platform, className }: { os?: string; platform?: string; className?: string }) {
  const fam = osFamily(os, platform);
  if (fam === "darwin") return <SiApple className={className} aria-label="macOS" />;
  if (fam === "windows") return <FaWindows className={className} aria-label="Windows" />;
  if (fam === "linux") {
    const s = `${platform ?? ""} ${os ?? ""}`.toLowerCase();
    const Icon = DISTROS.find(([re]) => re.test(s))?.[1] ?? SiLinux;
    return <Icon className={className} aria-label={platform || "Linux"} />;
  }
  return <Server className={className} aria-label="Server" />;
}
