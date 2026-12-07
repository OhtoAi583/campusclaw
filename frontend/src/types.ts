export type Role = 'teacher' | 'student'

export interface Identity {
  user_id: number
  username: string
  role: Role
  class_id: number
  class_name: string
}

export interface Material {
  id: number
  class_id: number
  title: string
  original_name: string
  size_bytes: number
  uploaded_by: number
  uploader_name: string
  created_at: string
  content?: string
}

export interface SearchResult {
  material_id: number
  material_title: string
  original_name: string
  chunk_index: number
  start_offset: number
  end_offset: number
  content: string
  score: number
}

export interface SearchResponse {
  query: string
  class_id: number
  count: number
  items: SearchResult[]
}

export interface Assignment {
  id: number
  class_id: number
  title: string
  prompt: string
  deadline: string
  created_by: number
  created_at: string
  submission_count: number
  my_status?: string
  my_score?: number
  closed: boolean
}

export interface Submission {
  id: number
  assignment_id: number
  student_id: number
  content: string
  status: string
  score?: number
  graded_by?: number
  graded_at?: string
  ai_score?: number
  ai_feedback?: string
  explanation?: string
  submitted_at: string
  student_name?: string
  assignment_title?: string
  effective_score?: number
  is_mistake: boolean
}
