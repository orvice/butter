import { createContext } from 'react'
import styles from './dial-picker.module.css'

// What a dial (DialPicker) needs of the page it opens in.

// dialScope is the class of the element whose dialBackdrops go out of focus
// while a dial in it is open.
export const dialScope = styles.scope
export const dialBackdrop = styles.backdrop

// DialActionSlot is where a dial puts its Use button: in the composer, where
// Send is otherwise.
export const DialActionSlot = createContext<HTMLElement | null>(null)
