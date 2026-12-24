// JSX fixture parsed by the shared JavaScript grammar.
import React from 'react'

export function Card({ title, items }) {
  const total = items.length
  const limit = 10
  return (
    <section className="card">
      <h1>{title}</h1>
      <p>Total: {total} / {limit}</p>
      <button onClick={() => console.log('open')}>Open</button>
    </section>
  )
}
