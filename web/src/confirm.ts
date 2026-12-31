import { ref } from 'vue'

export interface Question {
  title: string
  text: string
  yes: string
  danger?: boolean
}

export const question = ref<(Question & { answer: (yes: boolean) => void }) | null>(null)

/** Asks before an action. Resolves to false when the person gives up. */
export function confirm(q: Question): Promise<boolean> {
  question.value?.answer(false)
  return new Promise((resolve) => {
    question.value = {
      ...q,
      answer: (yes) => {
        question.value = null
        resolve(yes)
      },
    }
  })
}
