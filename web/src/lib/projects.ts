import { useData } from '../api/cache.ts'
import type { Project, ProjectsResponse } from '../api/types.ts'
import { byName } from './labels.ts'

/** Every project by name, or nothing while they are not known. */
export function useProjects(): Project[] | undefined {
  return useData<ProjectsResponse>('/projects').data?.projects.toSorted(byName)
}
