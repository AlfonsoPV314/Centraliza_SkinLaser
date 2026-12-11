# Centraliza · Backend (Go + PostgreSQL)

API del proyecto **Centraliza SkinLaser**. Implementa, endpoint por endpoint, los contratos que el frontend
define en `src/contracts/*.ts`: `auth`, `usuarios`, `ingesta`, `datos`, `plantillas`, `reportes`, `auditoria`
y `notificaciones` (+ `documentos` para los archivos originales). Los nombres de campos JSON, los códigos HTTP y los
mensajes de error (`ProblemaApi`: `tipo`, `titulo`, `detalle`, `estado`, `campo`) son los que el frontend espera.

## Arranque rápido

```bash
cd backend
docker compose up --build          # PostgreSQL + API en http://localhost:8080
```

Sin Docker: tener PostgreSQL 16, copiar `.env.example`, exportar sus variables y ejecutar:

```bash
go mod tidy        # la primera vez: descarga dependencias y genera go.sum
go run ./cmd/api   # aplica las migraciones solo, crea el primer admin y escucha en :8080
go test ./...
```

Con `SEMBRAR_DEMO=true` se crean `admin@skinlaser.cl` y `usuario@skinlaser.cl` (clave `SkinLaser#2025`), igual que el
prototipo. **Solo desarrollo**: con `ENTORNO=produccion` el servicio se niega a arrancar si esa opción está activa.
En producción defina `ADMIN_CORREO` y `ADMIN_CONTRASENA` para crear el primer administrador.

## Conectar el frontend

Copie la carpeta `frontend/` sobre el proyecto (agrega `src/infrastructure/http/cliente.ts` y reemplaza
`src/infrastructure/servicios.ts`) y cree `.env` con `VITE_API_URL=http://localhost:8080`. Con la variable vacía el
frontend sigue usando el backend simulado. Las vistas no cambian: el cliente implementa la misma interfaz `Servicios`.

## Arquitectura

Monolito modular: un binario, un esquema PostgreSQL, un paquete por microservicio del diseño. Cada tabla pertenece a un
solo módulo; los demás la usan a través de su servicio. Si más adelante se separan en servicios, las fronteras ya están
(`/auth/v1`, `/usuarios/v1`, …).

```
cmd/api                  arranque, rutas, middlewares, apagado ordenado
internal/config          variables de entorno
internal/apperr          errores Problem Details (mensajes en lenguaje del usuario)
internal/httpx           JSON, paginación, CORS, cabeceras, límite de intentos
internal/db              pool pgx, transacciones, migraciones embebidas (migrations/*.sql)
internal/domain          reglas puras portadas del frontend: RUN, fechas, montos, filtros, rangos,
                         duplicados, estadísticas, agregaciones de gráficos (con pruebas unitarias)
internal/usuarios        MS Usuarios y Roles: sesiones, contraseñas, perfil, verificación por código
internal/notificaciones  MS Notificaciones: SMTP + bandeja simulada de desarrollo
internal/auditoria       MS Auditoría
internal/datos           filas, columnas, errores, duplicados, pacientes, consultas
internal/ingesta         confirmar / historial / deshacer importaciones + Gestor Documental
internal/plantillas      MS Plantillas
internal/reportes        MS Reportes: Excel (excelize) y PDF (fpdf)
```

## Endpoints

| Módulo | Rutas |
|---|---|
| Auth | `POST /auth/v1/sesiones` · `GET /auth/v1/sesiones/actual` · `POST …/actual/renovar` · `DELETE …/actual` · `GET /auth/v1/registro/correo-disponible` · `POST /auth/v1/contrasena/recuperacion` · `POST /auth/v1/correo/recuperacion` · `GET /auth/v1/contrasena/tokens/{token}` · `POST /auth/v1/contrasena/restablecer` · `POST /auth/v1/contrasena/cambiar` |
| Usuarios | `GET/POST /usuarios/v1/usuarios` · `PATCH/DELETE …/{id}` · `PATCH /usuarios/v1/yo` · `PUT …/yo/preferencias` · `POST …/yo/contrasena/enlace` · `POST …/yo/correo/solicitudes` · `POST …/yo/telefono/solicitudes` · `POST …/yo/solicitudes/{id}/reenviar` · `…/confirmar` |
| Ingesta | `POST /ingesta/v1/importaciones` (JSON, o multipart: `peticion` + `archivos`) · `GET` (historial) · `POST …/{id}/deshacer` · `GET/PUT /ingesta/v1/columnas-ignoradas` · `GET /documentos/v1/importaciones/{id}/originales/{nombre}` |
| Datos | `GET /datos/v1/estado` · `columnas` · `columnas/uso` · `columnas/{clave}/valores` · `DELETE columnas/{clave}` · `POST duplicados/consulta` · `POST filas/consulta` · `POST filas/eliminar` · `filas-con-error` (GET, PUT, DELETE) · `duplicados-pendientes` (GET, POST …/{id}/resolver) · `pacientes/incompletos` · `PATCH pacientes/{doc}` · `POST consultas` · `POST consultas/conteo` |
| Plantillas | `GET/POST /plantillas/v1/plantillas` · `GET …/resumen` · `GET/PUT …/{id}` · `POST …/eliminar` · `…/restaurar` · `…/{id}/usos` |
| Reportes | `POST /reportes/v1/reportes` · `POST /reportes/v1/previsualizaciones` → enlaces; `GET /reportes/v1/descargas/{id}` (vigencia 1 h, solo quien lo generó) |
| Auditoría | `GET /auditoria/v1/eventos?tipo=&pagina=&porPagina=` (administradores) |
| Notificaciones | `GET /notificaciones/v1/mensajes-simulados` y `POST …/leidos` (solo con `NOTIFICACIONES_SIMULADAS=true`) |
| Salud | `GET /healthz` |

Todas las rutas, salvo inicio de sesión, recuperación de contraseña/correo y validación de token, exigen
`Authorization: Bearer <token>`.

## Decisiones de diseño que conviene conocer

- **Validación en el navegador, garantías en el servidor.** Las planillas se leen y validan en el Web Worker del
  frontend (como ya estaba). El servidor recibe filas procesadas y **no confía** en ellas a ciegas: rechaza filas con
  errores entre las que se guardan, recalcula la clave de duplicado, limita tamaños y aplica todo en **una transacción**.
- **Deshacer** funciona solo sobre la última importación activa (409 `hay-importaciones-posteriores` en otro caso) y
  restaura filas reemplazadas y fichas de pacientes al estado previo.
- **Sesiones opacas** (no JWT): se guarda solo el SHA-256 del token, vencen por inactividad (15 min, renovables) y se
  pueden revocar al instante (desactivar usuario, cambiar o restablecer contraseña).
- **Reportes en el servidor.** Excel con hoja de resumen, una hoja por tabla y gráficos nativos; PDF con tablas,
  medidas, texto y gráficos vectoriales (barras, líneas, áreas, torta/anillo, dispersión, mapa de calor). Los textos
  que empiezan con `= + - @` se neutralizan para evitar inyección de fórmulas en Excel.
- **Consultas.** Se evalúan en memoria con las mismas reglas que el frontend (filtros Y/O, rangos de fechas,
  consolidación en citas) y se cachean por una «versión de datos» guardada en PostgreSQL, válida entre instancias.

## Seguridad

Contraseñas con bcrypt (coste 12) y comparación de tiempo constante; mensajes de login que no revelan si el correo
existe; límite de intentos por IP+correo (429); recuperación de contraseña con tokens de un solo uso hasheados;
códigos de verificación de 6 dígitos con 5 intentos y vigencia de 5 min; protección contra «último administrador»;
CORS por lista blanca; cabeceras defensivas; límites de tamaño de cuerpo y de archivos (extensiones permitidas);
consultas SQL siempre parametrizadas; los archivos originales se sirven como descarga, nunca se interpretan.

## Lo que queda pendiente o requiere una decisión suya

1. **SMS y WhatsApp**: el correo sale por SMTP, pero estos canales necesitan un proveedor (p. ej. Twilio). Hay una
   interfaz `notificaciones.Proveedor` y `RegistrarProveedor("sms", …)`; sin proveedor el envío se omite con un aviso
   en el log. Mientras tanto, el cambio de correo/teléfono por código solo funciona con `NOTIFICACIONES_SIMULADAS`.
2. **Contraseña temporal por correo**: el alta de usuarios envía la contraseña temporal en el correo (así lo diseñó
   el prototipo) y el sistema no obliga a cambiarla al primer ingreso. Recomendable cambiarlo por un enlace de
   activación; es un ajuste pequeño en `usuarios.Crear`.
3. **Escala**: las consultas cargan los datos en memoria. Es adecuado para decenas de miles de filas; si crece mucho,
   conviene mover filtros y agregaciones a SQL.
4. **Archivos originales** se guardan en PostgreSQL (`bytea`). Para volúmenes grandes, pasar a almacenamiento de objetos.
5. **Importación del servidor**: no se parsean planillas en el servidor (el contrato `IngestaApi` no lo pide).
6. **Despliegue**: poner la API detrás de HTTPS y definir `CONFIAR_PROXY=true` solo si el proxy es propio.
