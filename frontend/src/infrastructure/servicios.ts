// Punto único de creación de los clientes de microservicios.
// Con VITE_API_URL definida se usa la API real (backend en Go); sin ella, el backend simulado del prototipo.
import type { Servicios } from "@/contracts"

let instancia: Promise<Servicios> | null = null

export function obtenerServicios(): Promise<Servicios> {
  if (!instancia) {
    instancia = import.meta.env.VITE_API_URL
      ? import("./http/cliente").then((m) => m.crearServiciosHttp())
      : import("./mock").then((m) => m.crearServiciosMock())
  }
  return instancia
}
