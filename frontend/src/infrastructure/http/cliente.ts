// Cliente HTTP real: implementa la misma interfaz `Servicios` que el backend simulado (infrastructure/mock),
// pero hablando con la API en Go. Las vistas no cambian: solo se cambia el punto de creación en servicios.ts.
import {
  ApiError,
  type ProblemaApi,
  type Servicios,
  type ArchivoGenerado,
  type ArchivoSubido,
} from "@/contracts"

const BASE = ((import.meta.env.VITE_API_URL as string | undefined) ?? "").replace(/\/$/, "")
const CLAVE_SESION = "centraliza.sesion" // misma clave que application/sesion.ts

type Consulta = Record<string, string | number | null | undefined>

interface Opciones {
  token?: string | null
  cuerpo?: unknown
  consulta?: Consulta
  form?: FormData
}

function aProblema(estado: number, cuerpo: unknown): ProblemaApi {
  const p = cuerpo as Partial<ProblemaApi> | null
  if (p && typeof p.detalle === "string") {
    return {
      tipo: p.tipo ?? "error",
      titulo: p.titulo ?? "Error",
      detalle: p.detalle,
      estado: p.estado ?? estado,
      campo: p.campo,
    }
  }
  return {
    tipo: "error-interno",
    titulo: "Error",
    detalle: "Ocurrió un problema inesperado. Vuelva a intentarlo en unos minutos.",
    estado,
  }
}

async function pedir(metodo: string, ruta: string, o: Opciones = {}): Promise<Response> {
  const url = new URL(BASE + ruta, window.location.origin)
  for (const [k, v] of Object.entries(o.consulta ?? {})) {
    if (v !== null && v !== undefined && v !== "") url.searchParams.set(k, String(v))
  }
  const cabeceras: Record<string, string> = {}
  if (o.token) cabeceras.Authorization = `Bearer ${o.token}`
  let body: BodyInit | undefined
  if (o.form) body = o.form // el navegador agrega el boundary de multipart
  else if (o.cuerpo !== undefined) {
    cabeceras["Content-Type"] = "application/json"
    body = JSON.stringify(o.cuerpo)
  }
  let r: Response
  try {
    r = await fetch(url, { method: metodo, headers: cabeceras, body })
  } catch {
    throw new ApiError({
      tipo: "sin-conexion",
      titulo: "Sin conexión",
      detalle: "No hay conexión con el servidor. Revise su internet e intente nuevamente.",
      estado: 0,
    })
  }
  if (!r.ok) {
    const cuerpo = await r.json().catch(() => null)
    throw new ApiError(aProblema(r.status, cuerpo))
  }
  return r
}

async function json<T>(metodo: string, ruta: string, o: Opciones = {}): Promise<T> {
  const r = await pedir(metodo, ruta, o)
  return (r.status === 204 ? undefined : await r.json()) as T
}

const sinRespuesta = async (metodo: string, ruta: string, o: Opciones = {}): Promise<void> => {
  await pedir(metodo, ruta, o)
}

const pag = (p: { pagina: number; porPagina: number }) => ({ pagina: p.pagina, porPagina: p.porPagina })
const seg = encodeURIComponent

export function crearServiciosHttp(): Servicios {
  const tokenGuardado = () => localStorage.getItem(CLAVE_SESION)

  return {
    auth: {
      iniciarSesion: (correo, contrasena) =>
        json("POST", "/auth/v1/sesiones", { cuerpo: { correo, contrasena } }),
      sesionActual: (token) => json("GET", "/auth/v1/sesiones/actual", { token }),
      renovar: (token) => json("POST", "/auth/v1/sesiones/actual/renovar", { token }),
      cerrarSesion: (token) => sinRespuesta("DELETE", "/auth/v1/sesiones/actual", { token }),
      correoDisponible: async (correo) =>
        (await json<{ disponible: boolean }>("GET", "/auth/v1/registro/correo-disponible", {
          token: tokenGuardado(),
          consulta: { correo },
        })).disponible,
      solicitarRecuperacionContrasena: (correo) =>
        sinRespuesta("POST", "/auth/v1/contrasena/recuperacion", { cuerpo: { correo } }),
      recuperarCorreo: (telefono, canal) =>
        sinRespuesta("POST", "/auth/v1/correo/recuperacion", { cuerpo: { telefono, canal } }),
      validarToken: (token) => json("GET", `/auth/v1/contrasena/tokens/${seg(token)}`),
      restablecerContrasena: (token, nueva) =>
        sinRespuesta("POST", "/auth/v1/contrasena/restablecer", { cuerpo: { token, nueva } }),
      cambiarContrasena: (tokenSesion, tokenConfirmacion, actual, nueva) =>
        sinRespuesta("POST", "/auth/v1/contrasena/cambiar", {
          token: tokenSesion,
          cuerpo: { tokenConfirmacion, actual, nueva },
        }),
    },

    usuarios: {
      listar: (token, q, p) => json("GET", "/usuarios/v1/usuarios", { token, consulta: { q, ...pag(p) } }),
      crear: (token, datos) => json("POST", "/usuarios/v1/usuarios", { token, cuerpo: datos }),
      actualizar: (token, id, cambios) =>
        json("PATCH", `/usuarios/v1/usuarios/${seg(id)}`, { token, cuerpo: cambios }),
      eliminar: (token, id) => sinRespuesta("DELETE", `/usuarios/v1/usuarios/${seg(id)}`, { token }),
      actualizarPerfil: (token, cambios) => json("PATCH", "/usuarios/v1/yo", { token, cuerpo: cambios }),
      guardarPreferencias: (token, preferencias) =>
        json("PUT", "/usuarios/v1/yo/preferencias", { token, cuerpo: preferencias }),
      solicitarEnlaceContrasena: (token, modo) =>
        sinRespuesta("POST", "/usuarios/v1/yo/contrasena/enlace", { token, cuerpo: { modo } }),
      solicitarCambioCorreo: (token, nuevoCorreo, canal) =>
        json("POST", "/usuarios/v1/yo/correo/solicitudes", { token, cuerpo: { nuevoCorreo, canal } }),
      solicitarCambioTelefono: (token, nuevoTelefono) =>
        json("POST", "/usuarios/v1/yo/telefono/solicitudes", { token, cuerpo: { nuevoTelefono } }),
      reenviarCodigo: (token, id) =>
        json("POST", `/usuarios/v1/yo/solicitudes/${seg(id)}/reenviar`, { token }),
      confirmarCodigo: (token, id, codigo) =>
        json("POST", `/usuarios/v1/yo/solicitudes/${seg(id)}/confirmar`, { token, cuerpo: { codigo } }),
    },

    notificaciones: {
      // El envío entre servicios es interno del backend: el navegador nunca envía mensajes.
      enviar: () => Promise.reject(new Error("Las notificaciones las envía el servidor.")),
      // La bandeja simulada solo existe en desarrollo (NOTIFICACIONES_SIMULADAS=true); si no, no hay nada que mostrar.
      listarSimulados: async () => {
        const token = tokenGuardado()
        if (!token) return []
        try {
          return await json("GET", "/notificaciones/v1/mensajes-simulados", { token })
        } catch (e) {
          if (e instanceof ApiError && [401, 404].includes(e.problema.estado)) return []
          throw e
        }
      },
      marcarLeidos: async () => {
        const token = tokenGuardado()
        if (!token) return
        try {
          await sinRespuesta("POST", "/notificaciones/v1/mensajes-simulados/leidos", { token })
        } catch (e) {
          if (!(e instanceof ApiError && [401, 404].includes(e.problema.estado))) throw e
        }
      },
    },

    ingesta: {
      confirmar: (token, peticion, originales?: ArchivoSubido[]) => {
        if (!originales?.length) return json("POST", "/ingesta/v1/importaciones", { token, cuerpo: peticion })
        const form = new FormData()
        form.append("peticion", JSON.stringify(peticion))
        for (const a of originales) form.append("archivos", a.contenido, a.nombre)
        return json("POST", "/ingesta/v1/importaciones", { token, form })
      },
      listar: (token, limite) => json("GET", "/ingesta/v1/importaciones", { token, consulta: { limite } }),
      deshacer: (token, id) => sinRespuesta("POST", `/ingesta/v1/importaciones/${seg(id)}/deshacer`, { token }),
      descargarOriginal: async (token, importacionId, nombre) => {
        const r = await pedir("GET", `/documentos/v1/importaciones/${seg(importacionId)}/originales/${seg(nombre)}`, { token })
        return { nombre, contenido: await r.blob() }
      },
      columnasIgnoradas: (token) => json("GET", "/ingesta/v1/columnas-ignoradas", { token }),
      fijarColumnasIgnoradas: (token, encabezados) =>
        json("PUT", "/ingesta/v1/columnas-ignoradas", { token, cuerpo: { encabezados } }),
    },

    datos: {
      estado: (token) => json("GET", "/datos/v1/estado", { token }),
      columnas: (token) => json("GET", "/datos/v1/columnas", { token }),
      valoresDistintos: (token, campo, limite) =>
        json("GET", `/datos/v1/columnas/${seg(campo)}/valores`, { token, consulta: { limite } }),
      buscarPorClaves: (token, claves) => json("POST", "/datos/v1/duplicados/consulta", { token, cuerpo: { claves } }),
      listarFilas: (token, q, p, filtros) =>
        json("POST", "/datos/v1/filas/consulta", { token, cuerpo: { q, filtros: filtros ?? null, ...pag(p) } }),
      eliminarFilas: async (token, seleccion) =>
        (await json<{ eliminadas: number }>("POST", "/datos/v1/filas/eliminar", { token, cuerpo: seleccion })).eliminadas,
      usoColumnas: (token) => json("GET", "/datos/v1/columnas/uso", { token }),
      eliminarColumna: (token, clave) => json("DELETE", `/datos/v1/columnas/${seg(clave)}`, { token }),
      filasConError: (token) => json("GET", "/datos/v1/filas-con-error", { token }),
      corregirFila: async (token, id, fila) =>
        (await json<{ resultado: "guardada" | "duplicada" }>("PUT", `/datos/v1/filas-con-error/${seg(id)}`, {
          token,
          cuerpo: { fila },
        })).resultado,
      descartarFilaConError: (token, id) => sinRespuesta("DELETE", `/datos/v1/filas-con-error/${seg(id)}`, { token }),
      duplicadosPendientes: (token) => json("GET", "/datos/v1/duplicados-pendientes", { token }),
      resolverDuplicado: (token, id, accion, combinada) =>
        sinRespuesta("POST", `/datos/v1/duplicados-pendientes/${seg(id)}/resolver`, {
          token,
          cuerpo: { accion, combinada },
        }),
      pacientesIncompletos: (token) => json("GET", "/datos/v1/pacientes/incompletos", { token }),
      actualizarPaciente: (token, doc, campos) =>
        sinRespuesta("PATCH", `/datos/v1/pacientes/${seg(doc)}`, { token, cuerpo: { campos } }),
      consultar: (token, c) => json("POST", "/datos/v1/consultas", { token, cuerpo: c }),
      contar: (token, c) => json("POST", "/datos/v1/consultas/conteo", { token, cuerpo: c }),
    },

    plantillas: {
      listar: (token, f) =>
        json("GET", "/plantillas/v1/plantillas", {
          token,
          consulta: { q: f.q, tipo: f.tipo, campo: f.campo, orden: f.orden, ...pag(f) },
        }),
      obtener: (token, id) => json("GET", `/plantillas/v1/plantillas/${seg(id)}`, { token }),
      crear: (token, datos) => json("POST", "/plantillas/v1/plantillas", { token, cuerpo: datos }),
      actualizar: (token, id, datos) =>
        json("PUT", `/plantillas/v1/plantillas/${seg(id)}`, { token, cuerpo: datos }),
      eliminar: (token, ids) => sinRespuesta("POST", "/plantillas/v1/plantillas/eliminar", { token, cuerpo: { ids } }),
      restaurar: (token, ids) => sinRespuesta("POST", "/plantillas/v1/plantillas/restaurar", { token, cuerpo: { ids } }),
      registrarUso: (token, id) => sinRespuesta("POST", `/plantillas/v1/plantillas/${seg(id)}/usos`, { token }),
      resumen: (token) => json("GET", "/plantillas/v1/plantillas/resumen", { token }),
    },

    reportes: (() => {
      // El servidor genera los archivos y devuelve enlaces de descarga; aquí se bajan como Blob.
      const generar = (ruta: string) => async (
        token: string,
        p: unknown,
        alAvanzar?: (paso: string) => void,
      ): Promise<ArchivoGenerado[]> => {
        alAvanzar?.("Generando en el servidor…")
        const res = await json<{
          archivos: { nombre: string; formato: "excel" | "pdf"; url: string }[]
          pasos: string[]
        }>("POST", ruta, { token, cuerpo: p })
        for (const paso of res.pasos) alAvanzar?.(paso)
        return Promise.all(
          res.archivos.map(async (a) => ({
            nombre: a.nombre,
            formato: a.formato,
            contenido: await (await pedir("GET", a.url, { token })).blob(),
          })),
        )
      }
      return {
        generar: generar("/reportes/v1/reportes"),
        previsualizar: generar("/reportes/v1/previsualizaciones"),
      } as Servicios["reportes"]
    })(),

    auditoria: {
      listar: (token, tipo, p) =>
        json("GET", "/auditoria/v1/eventos", { token, consulta: { tipo, ...pag(p) } }),
    },
  } as Servicios
}
