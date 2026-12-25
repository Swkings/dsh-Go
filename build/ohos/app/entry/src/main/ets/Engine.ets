import type { EngineOwner } from './EngineOwner';

// The remote HAP must not import or load the native Node host.
export const engine: EngineOwner | null = null;
