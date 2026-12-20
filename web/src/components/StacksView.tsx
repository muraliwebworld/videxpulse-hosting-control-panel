import React from 'react';
import { ArrowRight, Box, Cpu, Database, Globe, Workflow } from 'lucide-react';
import type { StackCategory } from './StackDetailView';

const STACK_CATEGORIES: {
  id: StackCategory;
  name: string;
  desc: string;
  icon: React.ReactNode;
}[] = [
  {
    id: 'custom',
    name: 'Custom Docker Apps',
    desc: 'Deploy any Docker Hub/GHCR image or paste a custom docker-compose.yml.',
    icon: <Box className="w-5 h-5 text-purple-400" />,
  },
  {
    id: 'wordpress',
    name: 'WordPress + Redis',
    desc: 'WordPress (latest version) + MariaDB (latest version) + tuned allkeys-lru Redis object cache.',
    icon: <Globe className="w-5 h-5 text-sky-400" />,
  },
  {
    id: 'n8n',
    name: 'n8n Automation',
    desc: 'Deploy n8n Lite (SQLite WAL for 1–2 GB VPS) or n8n Queue Mode (Postgres + Redis).',
    icon: <Workflow className="w-5 h-5 text-emerald-400" />,
  },
  {
    id: 'ollama',
    name: 'Ollama Local AI',
    desc: 'Self-hosted LLM inference engine wired to VidexPulse MCP diagnostics and n8n.',
    icon: <Cpu className="w-5 h-5 text-indigo-400" />,
  },
  {
    id: 'qdrant',
    name: 'Qdrant Vector DB',
    desc: 'High-speed vector similarity engine for local RAG knowledge bases.',
    icon: <Database className="w-5 h-5 text-amber-400" />,
  },
];

export function StacksView({ onSelectCategory }: { onSelectCategory: (cat: StackCategory) => void }) {
  return (
    <div className="space-y-6">
      <div>
        <h2 className="text-xl font-semibold text-white">AI &amp; App Stacks</h2>
        <p className="text-sm text-slate-400">
          Select an application category to deploy and manage isolated containers on{' '}
          <code className="text-indigo-400">videxpulse_net</code>.
        </p>
      </div>

      <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-4">
        {STACK_CATEGORIES.map((cat) => (
          <button
            key={cat.id}
            onClick={() => onSelectCategory(cat.id)}
            className="text-left bg-slate-900 hover:bg-slate-800/70 border border-slate-800 hover:border-indigo-500/40 rounded-xl p-5 flex flex-col justify-between space-y-4 transition group"
          >
            <div className="space-y-2.5">
              <div className="p-2.5 rounded-lg bg-slate-950 border border-slate-800 w-fit">{cat.icon}</div>
              <h3 className="font-semibold text-white text-base">{cat.name}</h3>
              <p className="text-xs text-slate-400 leading-relaxed">{cat.desc}</p>
            </div>
            <div className="flex items-center gap-1.5 text-xs font-medium text-indigo-400 group-hover:translate-x-0.5 transition">
              <span>Manage {cat.name}</span>
              <ArrowRight className="w-3.5 h-3.5" />
            </div>
          </button>
        ))}
      </div>
    </div>
  );
}
