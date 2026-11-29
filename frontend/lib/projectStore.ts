export interface SharedProject {
  id: string; // Unified Project Identifier (e.g., "PRJ-1704829104")
  title: string;
  location: string;
  description?: string;
  status: 'DRAFT' | 'NEEDS_VERIFICATION' | 'READY';
  bidCount: number;
  createdAt: string;
}

const STORAGE_KEY = 'buildbid_projects';

export const DEFAULT_PROJECTS: SharedProject[] = [
  {
    id: 'PRJ-1704829104',
    title: 'Şile Residential Complex — Kentsel Dönüşüm',
    location: 'Şile, İstanbul',
    status: 'READY',
    bidCount: 3,
    createdAt: '2026-11-24',
  },
];

export function getLocalProjects(): SharedProject[] {
  if (typeof window === 'undefined') return DEFAULT_PROJECTS;
  try {
    const raw = localStorage.getItem(STORAGE_KEY);
    return raw ? JSON.parse(raw) : DEFAULT_PROJECTS;
  } catch {
    return DEFAULT_PROJECTS;
  }
}

export function saveLocalProjects(projects: SharedProject[]) {
  if (typeof window === 'undefined') return;
  localStorage.setItem(STORAGE_KEY, JSON.stringify(projects));
}