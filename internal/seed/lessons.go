// Package seed holds the demo lessons inserted into an empty database.
package seed

// Lesson is the title and body of one demo lesson.
type Lesson struct {
	Title   string
	Content string
}

// Lessons returns the three demo lessons (Spanish, 600 to 1500 characters each).
func Lessons() []Lesson {
	return []Lesson{
		{
			Title: "Concurrencia en Go: goroutines y canales",
			Content: `Go incluye la concurrencia como parte del lenguaje. Una goroutine es una función que se ejecuta de forma concurrente con el resto del programa y se crea anteponiendo la palabra clave go a una llamada de función. Las goroutines son mucho más ligeras que los hilos del sistema operativo: empiezan con una pila de pocos kilobytes que crece según haga falta, y el planificador del runtime de Go las reparte sobre un número reducido de hilos.

Para coordinar goroutines, Go recomienda comunicarse mediante canales en lugar de compartir memoria. Un canal es un conducto tipado que se crea con make(chan T). Enviar con ch <- v y recibir con v := <-ch son operaciones que bloquean: en un canal sin búfer, el emisor espera hasta que otra goroutine reciba el valor. Un canal con búfer, creado con make(chan T, n), solo bloquea al emisor cuando el búfer está lleno. El emisor puede cerrar el canal con close(ch) para indicar que no habrá más valores, y un bucle for range sobre el canal termina cuando este se cierra y se vacía.

La sentencia select permite esperar en varios canales a la vez y ejecuta el primer caso que esté listo. Para esperar a que terminen varias goroutines se usa sync.WaitGroup, y para proteger datos compartidos, sync.Mutex. El detector de carreras, que se activa con go test -race, ayuda a encontrar accesos concurrentes sin sincronización.`,
		},
		{
			Title: "Índices en PostgreSQL",
			Content: `Un índice es una estructura de datos auxiliar que permite a PostgreSQL localizar filas sin recorrer toda la tabla. Sin un índice adecuado, una consulta con filtro debe hacer una lectura secuencial (Seq Scan) de todas las filas. El tipo de índice por defecto es B-tree, útil para comparaciones de igualdad y de rango (=, <, >, BETWEEN) y para ordenar con ORDER BY. Se crea con CREATE INDEX nombre ON tabla (columna), y las claves primarias y las restricciones UNIQUE crean un índice B-tree de forma automática.

Existen otros tipos de índice: Hash, para igualdad exacta; GIN, para valores compuestos como arreglos, jsonb y búsqueda de texto completo; GiST, para datos geométricos y rangos; y BRIN, para tablas muy grandes cuyos valores guardan correlación con su orden físico.

Un índice multicolumna sobre (a, b) sirve para consultas que filtran por a, o por a y b, pero normalmente no por b sola, porque el orden de las columnas importa. Un índice parcial, definido con una cláusula WHERE, indexa solo un subconjunto de las filas y ocupa menos espacio.

Los índices no son gratuitos: aceleran las lecturas, pero ralentizan INSERT, UPDATE y DELETE porque deben mantenerse al día, y consumen espacio en disco. Para saber si una consulta usa un índice se emplea EXPLAIN o EXPLAIN ANALYZE, que muestran el plan de ejecución. El planificador puede preferir una lectura secuencial cuando la consulta devuelve gran parte de la tabla.`,
		},
		{
			Title: "Arquitectura hexagonal (puertos y adaptadores)",
			Content: `La arquitectura hexagonal, propuesta por Alistair Cockburn y también llamada de puertos y adaptadores, separa la lógica de negocio de los detalles técnicos, como la base de datos, el framework web o los servicios externos. Su objetivo es que el núcleo de la aplicación se pueda probar y evolucionar sin depender de esas tecnologías.

El núcleo contiene el dominio (entidades y reglas de negocio) y los casos de uso (la lógica de aplicación). Se comunica con el exterior mediante puertos, que son interfaces definidas por el propio núcleo. Los puertos de entrada describen lo que la aplicación ofrece, por ejemplo un caso de uso para crear un pedido. Los puertos de salida describen lo que la aplicación necesita, por ejemplo un repositorio para guardar pedidos o un servicio para enviar correos.

Los adaptadores implementan los puertos. Un adaptador de entrada traduce una petición externa, como una solicitud HTTP, en una llamada a un caso de uso. Un adaptador de salida implementa un puerto de salida con una tecnología concreta, como PostgreSQL o el cliente de una API externa.

La regla de dependencia establece que las dependencias apuntan siempre hacia el núcleo: el dominio no conoce a los adaptadores. Gracias a esto se pueden sustituir adaptadores, por ejemplo usar un repositorio en memoria en las pruebas, sin modificar la lógica de negocio.`,
		},
	}
}
